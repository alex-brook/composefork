package test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/alex-brook/composefork"
)

// TestAPI proves an importing program can drive a fork without standing in its
// worktree, and gets results back as values rather than printed text. It sets no
// SystemImage, so it also proves that everything but Cache works without one.
// The subtests share one Up and are not independent.
func TestAPI(t *testing.T) {
	ctx := context.Background()
	parent, forks := setupForksTest(t, "feature")
	fork := forks[0]

	var out bytes.Buffer
	client, err := composefork.New(composefork.Options{Dir: fork.dir, Out: &out})
	assertNoError(t, err)

	status, err := client.Up(ctx)
	assertNoError(t, err)

	t.Run("up reports status", func(t *testing.T) {
		if status.Project != fork.project {
			t.Errorf("Project = %q, want %q", status.Project, fork.project)
		}
		for _, service := range status.Services {
			if service.Name != "web" {
				continue
			}
			if service.Health != "healthy" || len(service.Ports) == 0 || service.Ports[0].HostPort == 0 {
				t.Errorf("web = %+v, want it healthy with a published port", service)
			}
			return
		}
		t.Errorf("no web in %+v", status.Services)
	})

	t.Run("ls", func(t *testing.T) {
		listed, err := client.Ls(ctx)
		assertNoError(t, err)
		want := composefork.Fork{Project: fork.project, Parent: parent, Dir: fork.dir}
		for _, got := range listed {
			if got == want {
				return
			}
		}
		t.Errorf("Ls() = %+v, want it to include %+v", listed, want)
	})

	t.Run("exec", func(t *testing.T) {
		out.Reset()
		assertNoError(t, client.Exec(ctx, "web", "echo", "composefork-marker"))
		assertContains(t, out.String(), "composefork-marker")

		exitErr, ok := errors.AsType[*composefork.ExitError](client.Exec(ctx, "web", "sh", "-c", "exit 7"))
		if !ok || exitErr.Code != 7 {
			t.Errorf("exit 7 gave %v, want an ExitError with code 7", exitErr)
		}
	})

	t.Run("restart", func(t *testing.T) {
		assertNoError(t, client.Restart(ctx, "web"))
		assertContainerRunning(t, parent, "web")
	})

	t.Run("cache needs an image", func(t *testing.T) {
		if err := client.Cache(ctx); !errors.Is(err, composefork.ErrNoSystemImage) {
			t.Errorf("Cache() = %v, want ErrNoSystemImage", err)
		}
	})

	assertNoError(t, client.Down(ctx))
	assertNoContainers(t, parent)
}

// TestAPIRefusesMainWorktree proves an importer can recognise the refusal to
// operate on a main checkout without matching on its message.
func TestAPIRefusesMainWorktree(t *testing.T) {
	dir, project := newRepo(t)
	populateProject(t, dir, project)

	client, err := composefork.New(composefork.Options{Dir: dir})
	assertNoError(t, err)
	if _, err := client.Ps(context.Background()); !errors.Is(err, composefork.ErrMainWorktree) {
		t.Errorf("Ps() = %v, want ErrMainWorktree", err)
	}
}
