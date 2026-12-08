package composefork

import (
	"context"
	"fmt"

	"github.com/docker/compose/v5/pkg/api"
)

// Down removes the fork's containers, images and volumes.
func (c *Client) Down(ctx context.Context) error {
	// Resolve parent / master project
	c.log.Println("Loading parent project")
	project, err := c.loadFork(ctx)
	if err != nil {
		return err
	}

	c.log.Println("Tearing down project", project.Name)
	err = c.compose.Down(ctx, project.Name, api.DownOptions{
		Volumes:       true,
		RemoveOrphans: true,
		Images:        "local",
	})
	if err != nil {
		return fmt.Errorf("error tearing down project: %w", err)
	}

	return nil
}
