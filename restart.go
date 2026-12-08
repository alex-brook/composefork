package composefork

import (
	"context"
	"fmt"

	"github.com/docker/compose/v5/pkg/api"
)

// Restart restarts the named services, or the whole fork if there are none.
func (c *Client) Restart(ctx context.Context, services ...string) error {
	project, err := c.loadFork(ctx)
	if err != nil {
		return err
	}

	err = c.compose.Restart(ctx, project.Name, api.RestartOptions{
		Services: services,
	})
	if err != nil {
		return fmt.Errorf("error restarting: %w", err)
	}

	return nil
}
