package composefork

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alex-brook/composefork/internal"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Up builds and starts the fork, and waits for its services to be healthy. A
// service without a healthcheck only has to be running.
func (c *Client) Up(ctx context.Context) (*Status, error) {
	if err := internal.RequireWorktree(c.dir); err != nil {
		return nil, err
	}

	sourceRoot, destRoot, err := internal.WorktreeRoots(c.dir)
	if err != nil {
		return nil, err
	}

	// git only checks tracked files into a linked worktree, so a fork an agent
	// made for itself starts without .env, and the parent project name with it
	c.log.Println("Copying .worktreeinclude files")
	if err := internal.CopyWorktreeIncludes(sourceRoot, destRoot); err != nil {
		c.log.Println("warning: .worktreeinclude:", err)
	}

	// Resolve parent / master project
	c.log.Println("Loading parent project")
	project, err := internal.NewProject(ctx, c.dir, "")
	if err != nil {
		return nil, fmt.Errorf("error loading project: %w", err)
	}

	composeProject, err := project.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("error creating project: %w", err)
	}

	// Build the master project
	c.log.Println("Building", composeProject.Name)
	err = c.compose.Build(ctx, composeProject, api.BuildOptions{})
	if err != nil {
		return nil, fmt.Errorf("error building project: %w", err)
	}

	// A volume that is already there holds this project's own data. Only the ones
	// Create is about to make are empty, and only those can take a snapshot
	existing, err := c.volumeNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("error listing volumes: %w", err)
	}

	err = c.compose.Create(ctx, composeProject, api.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("error creating project: %w", err)
	}

	err = c.importVolumes(ctx, project, composeProject, existing)
	if err != nil {
		return nil, fmt.Errorf("error importing volumes: %w", err)
	}

	// Bring a child project up
	c.log.Println("Bringing up project", composeProject.Name)
	err = c.compose.Up(ctx, composeProject, api.UpOptions{Create: api.CreateOptions{}, Start: api.StartOptions{Wait: true}})
	if err != nil {
		return nil, fmt.Errorf("up error: %w", err)
	}

	return c.status(ctx, composeProject.Name)
}

func (c *Client) importVolumes(ctx context.Context, project *internal.Project, composeProject *types.Project, existing map[string]bool) error {
	dir, err := cacheDir()
	if err != nil {
		return fmt.Errorf("error copying volumes: %w", err)
	}

	binds := []string{fmt.Sprintf("%s:/cache", dir)}

	commands := []string{"import"}
	for _, vol := range composeProject.Volumes {
		// Untar overwrites every path the snapshot holds, so restoring into a volume
		// that already has data replaces whatever the project did since it was made
		if existing[vol.Name] {
			continue
		}

		// set up the commands the container will run to copy the cached
		// snapshots into the child volumes
		expectedTarball := fmt.Sprintf("%s_%s.tar", project.Parent.Name, strings.TrimPrefix(vol.Name, composeProject.Name+"_"))
		_, err := os.Stat(filepath.Join(dir, expectedTarball))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		inputPath := filepath.Join("/cache", expectedTarball)
		outputPath := filepath.Join("/out", vol.Name)
		commands = append(commands, fmt.Sprintf("%s:%s", inputPath, outputPath))

		// set up binds so container can find the volumes
		binds = append(binds, fmt.Sprintf("%s:/out/%s", vol.Name, vol.Name))
	}

	// Nothing to do, no volumes
	if len(binds) <= 1 {
		return nil
	}

	// The snapshot only saves time, so an importer without the image can still start
	if len(c.systemImage) == 0 {
		c.log.Println("warning: not restoring cached volumes:", ErrNoSystemImage)
		return nil
	}

	c.log.Println("Restoring cached volumes")

	id, err := c.createSystemContainer(ctx, project.Labels(), client.ContainerCreateOptions{
		Config: &container.Config{
			Cmd: commands,
		},
		HostConfig: &container.HostConfig{
			Binds:      binds,
			AutoRemove: false,
			UsernsMode: "host", // Pass through uids
		},
	})
	if err != nil {
		return err
	}

	waitResult := c.docker.Client().ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case err := <-waitResult.Error:
		return err
	case status := <-waitResult.Result:
		if status.StatusCode != 0 {
			return fmt.Errorf("container exited with code %d", status.StatusCode)
		}
	}

	_, err = c.docker.Client().ContainerRemove(ctx, id, client.ContainerRemoveOptions{})
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) volumeNames(ctx context.Context) (map[string]bool, error) {
	// Unfiltered on purpose: a volume with an explicit name: or external: true
	// carries no project label, and those are the ones it would hurt most to hit
	volumes, err := c.docker.Client().VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, err
	}

	names := make(map[string]bool, len(volumes.Items))
	for _, vol := range volumes.Items {
		names[vol.Name] = true
	}
	return names, nil
}
