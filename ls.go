package composefork

import (
	"context"
	"fmt"

	"github.com/alex-brook/composefork/internal"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"
)

// Fork identifies a forked compose project.
type Fork struct {
	Project string // compose project name
	Parent  string // compose project it was forked from
	Dir     string // worktree it was created from, usable as Options.Dir
}

// Ls lists every fork on this machine, across all repositories.
func (c *Client) Ls(ctx context.Context) ([]Fork, error) {
	f := client.Filters{}
	f.Add("label", internal.COMPOSEFORK_PROJECT_LABEL)

	containers, err := c.docker.Client().ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, fmt.Errorf("error listing containers: %w", err)
	}

	seen := make(map[string]bool)
	var forks []Fork
	for _, item := range containers.Items {
		// System containers carry our labels but belong to no compose project
		project := item.Labels[api.ProjectLabel]
		if project == "" || seen[project] {
			continue
		}

		seen[project] = true
		forks = append(forks, Fork{
			Project: project,
			Parent:  item.Labels[internal.COMPOSEFORK_PROJECT_LABEL],
			Dir:     item.Labels[internal.COMPOSEFORK_DIR_LABEL],
		})
	}
	return forks, nil
}
