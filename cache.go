package composefork

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/alex-brook/composefork/internal"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/docker/pkg/namesgenerator"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Cache snapshots the volumes of a freshly started copy of the main checkout's
// project, for Up to seed new forks with.
func (c *Client) Cache(ctx context.Context) error {
	if len(c.systemImage) == 0 {
		return ErrNoSystemImage
	}

	c.log.Println("Creating a volume cache...")

	// Always prepare caches based off the main worktree. A child worktree could've
	// made changes to the dependencies
	rootDir, err := internal.ProjectRoot(c.dir)
	if err != nil {
		return err
	}
	c.log.Println("Using main worktree", rootDir)

	randomName := namesgenerator.GetRandomName(0)

	project, err := internal.NewProject(ctx, rootDir, randomName)
	if err != nil {
		return fmt.Errorf("error loading project: %w", err)
	}

	composeProject, err := project.Load(ctx)
	if err != nil {
		return fmt.Errorf("error loading project: %w", err)
	}

	err = c.compose.Build(ctx, composeProject, api.BuildOptions{})
	if err != nil {
		return fmt.Errorf("error building project: %w", err)
	}

	err = c.compose.Create(ctx, composeProject, api.CreateOptions{})
	if err != nil {
		return fmt.Errorf("error creating project: %w", err)
	}

	err = c.compose.Up(ctx, composeProject, api.UpOptions{Create: api.CreateOptions{}, Start: api.StartOptions{Wait: true}})
	if err != nil {
		return fmt.Errorf("error bringing up project: %w", err)
	}

	err = c.compose.Stop(ctx, composeProject.Name, api.StopOptions{})
	if err != nil {
		return fmt.Errorf("error stopping project: %w", err)
	}

	dir, err := cacheDir()
	if err != nil {
		return err
	}

	tarballPaths, err := c.exportVolumes(ctx, dir, composeProject)
	if err != nil {
		return err
	}

	err = c.compose.Down(ctx, composeProject.Name, api.DownOptions{
		Volumes:       true,
		RemoveOrphans: true,
		Images:        "local",
	})
	if err != nil {
		return fmt.Errorf("error tearing down project: %w", err)
	}

	err = withDirLock(dir, func() error {
		for _, tarballPath := range tarballPaths {
			newPath := strings.ReplaceAll(tarballPath, randomName, project.Parent.Name)
			err := os.Rename(tarballPath, newPath)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	return nil
}

func cacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, internal.APP_NAME)
	return dir, nil
}

func (c *Client) exportVolumes(ctx context.Context, dir string, project *types.Project) ([]string, error) {
	results := []string{}

	dir, err := cacheDir()
	if err != nil {
		return results, fmt.Errorf("error copying volumes: %w", err)
	}

	err = os.MkdirAll(dir, 0755)
	if err != nil {
		return results, fmt.Errorf("error copying volumes: %w", err)
	}

	binds := []string{fmt.Sprintf("%s:/out", dir)}
	commands := []string{"export"}

	for _, vol := range project.Volumes {
		binds = append(binds, fmt.Sprintf("%s:/in/%s:ro", vol.Name, vol.Name))
		tarballName := fmt.Sprintf("%s.tar", vol.Name)
		inputPath := filepath.Join("/in", vol.Name)
		outputPath := filepath.Join("/out", tarballName)
		commands = append(commands, fmt.Sprintf("%s:%s", inputPath, outputPath))
		results = append(results, filepath.Join(dir, tarballName))
	}

	id, err := c.createSystemContainer(ctx, internal.ProjectLabels(project.Name, project.WorkingDir), client.ContainerCreateOptions{
		Config: &container.Config{
			Cmd: commands,
		},
		HostConfig: &container.HostConfig{
			Binds:      binds,
			AutoRemove: true,
			UsernsMode: "host",
		},
	})
	if err != nil {
		return results, err
	}

	waitResult := c.docker.Client().ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case err := <-waitResult.Error:
		return results, err
	case status := <-waitResult.Result:
		if status.StatusCode != 0 {
			return results, fmt.Errorf("container exited with code %d", status.StatusCode)
		}
	}

	c.log.Println("Finished caching")
	return results, nil
}

func withDirLock(dir string, f func() error) error {
	dir, err := cacheDir()
	if err != nil {
		return err
	}

	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()

	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(d.Fd()), syscall.LOCK_UN)

	return f()
}
