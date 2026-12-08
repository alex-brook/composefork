package test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"text/template"
	"time"

	"github.com/alex-brook/composefork/cmd"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// primeParent brings the parent project up and waits for health so its volumes
// are populated the way a normal `docker compose up` would, then stops it
// leaving them in place. `cache` snapshots a throwaway project of its own, so
// these are the developer's own volumes, not the source of the snapshot.
// Registers cleanup that removes the parent and its volumes.
//
// This shells out to `docker compose` (rather than the compose library used
// elsewhere) because the library can't run this authored, build-based parent
// project the way the CLI does — the CLI handles build→image resolution and
// depends_on sequencing that the library only does for the app's already
// image-resolved fork projects.
func primeParent(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { composeParent(t, "down", "-v") })
	composeParent(t, "up", "-d", "--wait")
	composeParent(t, "down") // remove containers, keep the primed volumes
}

// composeParent runs `docker compose <args>` against the parent project in the
// test's working dir (using the .env setupTest wrote).
func composeParent(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("docker", append([]string{"compose"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("docker compose %v: %v", args, err)
	}
}

// reclaimTempDir deletes everything under dir from inside a container. The
// project's services run as root, so on a daemon without userns remapping
// (GitHub's runners) the Rails log/ and tmp/ trees they create in the
// bind-mounted worktree are root-owned, and t.TempDir's cleanup can't unlink
// them. Container root owns those files whichever uid the daemon maps it to.
func reclaimTempDir(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("docker", "run", "--rm", "-v", dir+":/w", "alpine",
		"find", "/w", "-mindepth", "1", "-maxdepth", "1", "-exec", "rm", "-rf", "{}", "+")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("reclaiming %s: %v\n%s", dir, err, out)
	}
}

// runGit runs a git command in dir, wiring output through and failing the test
// on error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

// initGitRepo makes dir a git repository so the app's main-worktree detection
// has a repo to inspect.
func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init")
}

// dockerClient builds a Docker API client for querying/cleaning up test
// resources. Fatal on failure — every caller needs a working daemon.
func dockerClient(t *testing.T) client.APIClient {
	t.Helper()
	cli, err := command.NewDockerCli()
	if err != nil {
		t.Fatalf("error creating docker cli: %v", err)
	}
	if err := cli.Initialize(&flags.ClientOptions{}, command.WithOutputStream(os.Stdout)); err != nil {
		t.Fatalf("error initializing docker cli: %v", err)
	}
	return cli.Client()
}

// Written out rather than shared with the library: forks already running carry
// this label, so changing it would orphan them.
const projectLabel = "com.github.alex-brook.composefork.project"

const dotEnvTemplate = `COMPOSE_FILE=.devcontainer/compose.yml
COMPOSE_PROJECT_NAME={{.ProjectName}}
`

func executeCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	root := cmd.NewRootCmd()
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

// newRepo makes an isolated git repo in a temp dir and registers Docker cleanup,
// returning the repo dir and the derived project (parent) name. It does not copy
// the project files or change directory — callers do that for whichever working
// dir (main checkout or linked worktree) the test exercises.
func newRepo(t *testing.T) (dir, project string) {
	t.Helper()

	// Isolate the cache dir (os.UserCacheDir honors XDG_CACHE_HOME on Linux) so
	// cold-up sees no cache and the cache command never touches the real ~/.cache.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// The app detects the main checkout vs. a linked worktree via git, so the
	// project needs a real repo to run in.
	dir = t.TempDir()
	// Registered after t.TempDir so it runs before the temp dir removal, and
	// before the docker cleanup so it runs after it — cleanups are LIFO.
	t.Cleanup(func() { reclaimTempDir(t, filepath.Dir(dir)) })

	initGitRepo(t, dir)

	// Derive a project name from t.TempDir's unique-per-run parent segment (the
	// leaf is only a per-call counter), lowercased for compose. This isolates each
	// run — a shared name lets an interrupted run's leftovers collide with (and
	// poison) later runs.
	project = strings.ToLower(filepath.Base(filepath.Dir(dir)))

	t.Cleanup(func() { cleanupDocker(t, project) })

	return dir, project
}

// dummyDir is the fixture, resolved while the working directory is still the
// package dir: populateProject also runs after a test has chdir'd into its own
// checkout, where a relative path no longer finds it.
var dummyDir = mustAbs("dummy")

func mustAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		log.Fatalf("resolving %q: %v", path, err)
	}
	return abs
}

// populateProject copies the dummy compose project into dir and writes a .env
// pointing at it with the given project name.
func populateProject(t *testing.T, dir, project string) {
	t.Helper()

	if err := os.CopyFS(dir, os.DirFS(dummyDir)); err != nil {
		log.Fatalf("couldn't copy dummy: %v", err)
	}

	// The fixture is copied from the working tree, so gitignored paths present in a
	// developer's checkout ride along. A stale tmp/pids/server.pid left by a manual
	// run is the one that bites: Rails reads it, finds the recorded pid alive in the
	// fresh container's pid namespace, and refuses to boot. CI checks out clean and
	// never has these, so drop them and match it.
	for _, d := range []string{"tmp", "log"} {
		if err := os.RemoveAll(filepath.Join(dir, d)); err != nil {
			t.Fatalf("removing %s from the fixture copy: %v", d, err)
		}
	}

	var buf bytes.Buffer
	template.
		Must(template.New("dotenv").Parse(dotEnvTemplate)).
		Execute(&buf, struct{ ProjectName string }{ProjectName: project})
	if err := os.WriteFile(filepath.Join(dir, ".env"), buf.Bytes(), 0644); err != nil {
		log.Fatalf("couldn't create .env: %v", err)
	}
}

// addWorktree creates a linked git worktree named `name` off the repo at repoDir
// and returns its path. A worktree checks out a commit, so the repo needs a HEAD;
// an empty one is created the first time (the checkout is empty — populateProject
// writes the project files afterward). Distinct names give isolated worktrees:
// separate branches and, via forkName, separate compose project names.
func addWorktree(t *testing.T, repoDir, name string) string {
	t.Helper()

	if exec.Command("git", "-C", repoDir, "rev-parse", "--verify", "-q", "HEAD").Run() != nil {
		runGit(t, repoDir,
			"-c", "user.email=test@example.com", "-c", "user.name=test",
			"commit", "--allow-empty", "-m", "init")
	}

	wt := filepath.Join(t.TempDir(), name)
	runGit(t, repoDir, "worktree", "add", wt)

	return wt
}

// bakeMarker appends an instruction to the worktree's Dockerfile that bakes a
// unique marker into the built image, so a test can prove the image was rebuilt
// from this worktree's own source. Appended last so prior build layers stay
// cached.
func bakeMarker(t *testing.T, dir, marker string) {
	t.Helper()
	path := filepath.Join(dir, ".devcontainer", "Dockerfile")
	fh, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatalf("opening %q: %v", path, err)
	}
	defer fh.Close()
	if _, err := fmt.Fprintf(fh, "\nENV COMPOSEFORK_MARKER=%s\n", marker); err != nil {
		t.Fatalf("writing marker to %q: %v", path, err)
	}
}

// fork is a linked worktree and the compose project name it runs under.
type fork struct {
	dir     string
	project string
}

// setupForksTest prepares an isolated repo with one linked worktree per name,
// each populated as a fork. It returns the parent project name (the label value
// assertions filter on) and the forks. It does not change directory — callers
// chdir into a fork before driving the app there.
func setupForksTest(t *testing.T, names ...string) (parent string, forks []fork) {
	t.Helper()

	dir, parent := newRepo(t)
	for _, name := range names {
		wt := addWorktree(t, dir, name)
		populateProject(t, wt, parent)
		forks = append(forks, fork{dir: wt, project: parent + "-" + name})
	}

	return parent, forks
}

// setupTest prepares an isolated project in the main worktree and registers
// Docker cleanup. It returns the project name (the composefork.project label
// value) so assertions can be scoped to this test's resources.
func setupTest(t *testing.T) string {
	t.Helper()

	dir, project := newRepo(t)
	populateProject(t, dir, project)
	t.Chdir(dir)

	return project
}

// setupWorktreeTest prepares an isolated project in a single real linked git
// worktree, exercising the fork path, and chdirs into it. It returns the parent
// project name (the label value assertions filter on) and the fork's own compose
// project name.
func setupWorktreeTest(t *testing.T) (project, fork string) {
	t.Helper()

	parent, forks := setupForksTest(t, "feature")
	t.Chdir(forks[0].dir)

	return parent, forks[0].project
}

func cleanupDocker(t *testing.T, projectName string) {
	t.Helper()
	fmt.Println("cleaning up", projectName)
	ctx := context.Background()
	f := make(client.Filters).Add("label", fmt.Sprintf("%s=%s", projectLabel, projectName))
	var errs []error

	docker := dockerClient(t)

	// 1. Containers — force-kill running ones, remove their anon volumes.
	//    All:true so running AND stopped are included.
	cList, err := docker.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		errs = append(errs, err)
	} else {
		for _, c := range cList.Items {
			if _, err := docker.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{
				Force:         true, // kill if running
				RemoveVolumes: true,
			}); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// 2. Networks — must come after the containers that were attached to them.
	nList, err := docker.NetworkList(ctx, client.NetworkListOptions{Filters: f})
	if err != nil {
		errs = append(errs, err)
	} else {
		for _, n := range nList.Items {
			if _, err := docker.NetworkRemove(ctx, n.ID, client.NetworkRemoveOptions{}); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// 3. Volumes — force removes even if referenced/in-use.
	vList, err := docker.VolumeList(ctx, client.VolumeListOptions{Filters: f})
	if err != nil {
		errs = append(errs, err)
	} else {
		for _, v := range vList.Items {
			if _, err := docker.VolumeRemove(ctx, v.Name, client.VolumeRemoveOptions{Force: true}); err != nil {
				errs = append(errs, err)
			}
		}
	}

	// Images are shared between forks, so match on Compose's own project label
	// rather than ours.
	imgF := make(client.Filters).Add("label", fmt.Sprintf("com.docker.compose.project=%s", projectName))
	iList, err := docker.ImageList(ctx, client.ImageListOptions{All: true, Filters: imgF})
	if err != nil {
		errs = append(errs, err)
	} else {
		for _, img := range iList.Items {
			if _, err := docker.ImageRemove(ctx, img.ID, client.ImageRemoveOptions{
				Force:         true,
				PruneChildren: true,
			}); err != nil {
				errs = append(errs, err)
			}
		}
	}

	joinedErr := errors.Join(errs...)
	if errs != nil {
		log.Fatalf("teardown error: %v", joinedErr)
	}
}

// crashService kills the service's containers the way a real crash arrives —
// abruptly, with no `down` and no compose bookkeeping — and waits for the
// daemon to confirm they stopped, so a following assertion isn't racing the
// kill.
func crashService(t *testing.T, project, service string) {
	t.Helper()

	cs := forkContainers(t, project, service)
	if len(cs) == 0 {
		t.Fatalf("expected a container for service %q in project %q to crash, found none", service, project)
	}

	docker := dockerClient(t)
	ctx := context.Background()
	for _, c := range cs {
		// Start waiting before the kill: the container can exit first, and a wait
		// registered afterwards would block on a transition already past.
		wait := docker.ContainerWait(ctx, c.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
		if _, err := docker.ContainerKill(ctx, c.ID, client.ContainerKillOptions{Signal: "SIGKILL"}); err != nil {
			t.Fatalf("killing service %q container %s: %v", service, c.ID, err)
		}
		select {
		case err := <-wait.Error:
			t.Fatalf("waiting for service %q container %s to stop: %v", service, c.ID, err)
		case <-wait.Result:
		case <-time.After(30 * time.Second):
			t.Fatalf("service %q container %s still running 30s after SIGKILL", service, c.ID)
		}
	}
}

const (
	// The developer's local database. Rails keeps it in storage/, git never
	// carries it, and losing it is what a fork notices first.
	localDBPath = "storage/local.sqlite3"
	localDBBody = "composefork-local-database"

	// .worktreeinclude names storage/ whole, which is how a developer asks for
	// local uploads and databases. git tracks storage/.keep, so a new worktree
	// already holds part of the directory and the seed has to fill in the rest
	// around it.
	localDir = "storage"
)

// worktreeIgnored is what git is told to leave behind, so a linked worktree
// starts without it. .env is the one that hurts — composefork reads the parent
// project name from it.
var worktreeIgnored = []string{".env", localDBPath}

// worktreeIncluded is what the fixture's .worktreeinclude lists. A plain file
// and a directory, so the copy has to read the list rather than special-case .env.
var worktreeIncluded = []string{".env", localDir}

// writeFile writes content to path, creating parent directories.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("creating %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("writing %q: %v", path, err)
	}
}

// commitProject commits everything in the checkout that isn't gitignored, so a
// linked worktree added afterwards checks the project out — and the ignored
// files stay behind, which is the point of the fixture.
func commitProject(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "add", "-A")
	runGit(t, dir,
		"-c", "user.email=test@example.com", "-c", "user.name=test",
		"commit", "-m", "project")
}

// setupAgentForkTest prepares the worktree an agent makes for itself: a plain
// `git worktree add` on a repo whose local files are gitignored and listed in
// .worktreeinclude. The Claude app copies those files into a new worktree; git
// does not, so this fork checks out the tracked project alone. Chdirs into the
// fork and returns the parent project name, the main checkout dir and the fork
// dir.
func setupAgentForkTest(t *testing.T) (parent, mainDir, forkDir string) {
	t.Helper()

	mainDir, parent = newRepo(t)
	populateProject(t, mainDir, parent)
	writeFile(t, filepath.Join(mainDir, localDBPath), localDBBody)

	writeFile(t, filepath.Join(mainDir, ".gitignore"), strings.Join(worktreeIgnored, "\n")+"\n")
	writeFile(t, filepath.Join(mainDir, ".worktreeinclude"), strings.Join(worktreeIncluded, "\n")+"\n")
	commitProject(t, mainDir)

	forkDir = addWorktree(t, mainDir, "feature")
	t.Chdir(forkDir)

	return parent, mainDir, forkDir
}

// runInVolume runs a shell script in a throwaway container with the named volume
// mounted at /v, returning its stdout. Volume contents are root-owned and only
// reachable from inside the daemon, so a test that needs to look at them has to
// go through a container.
func runInVolume(t *testing.T, volume, script string) string {
	t.Helper()
	cmd := exec.Command("docker", "run", "--rm", "-v", volume+":/v", "alpine", "sh", "-c", script)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("docker run in volume %q (%s): %v", volume, script, err)
	}
	return strings.TrimSpace(out.String())
}

// gemFile returns the path of an installed gem's file in the named bundle volume,
// relative to the volume root. Import untars over the volume rather than
// replacing it, so only a file the snapshot already holds can tell a skipped
// restore from a repeated one — and a file under gems/ is one the entrypoint's
// `bundle install` won't rewrite on the next start.
func gemFile(t *testing.T, volume string) string {
	t.Helper()
	path := runInVolume(t, volume, "find /v/gems -type f | head -1")
	if path == "" {
		t.Fatalf("volume %q holds no installed gems", volume)
	}
	return strings.TrimPrefix(path, "/v/")
}

func readVolumeFile(t *testing.T, volume, path string) string {
	t.Helper()
	return runInVolume(t, volume, fmt.Sprintf("cat %q", "/v/"+path))
}

func writeVolumeFile(t *testing.T, volume, path, content string) {
	t.Helper()
	runInVolume(t, volume, fmt.Sprintf("printf %%s %q > %q", content, "/v/"+path))
}
