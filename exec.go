package composefork

import (
	"context"
	"errors"
	"fmt"

	"github.com/docker/cli/cli"
	"github.com/docker/compose/v5/pkg/api"
)

// ExitError is returned by [Client.Exec] when the command exits non-zero.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.Code)
}

// Exec runs a command in a running service, writing its output to Options.Out.
// Neither a TTY nor stdin is attached.
func (c *Client) Exec(ctx context.Context, service string, command ...string) error {
	project, err := c.loadFork(ctx)
	if err != nil {
		return err
	}

	opts := api.RunOptions{
		Service:     service,
		Command:     command,
		Tty:         false,
		Interactive: false,
	}

	_, err = c.compose.Exec(ctx, project.Name, opts)
	if statusErr, ok := errors.AsType[cli.StatusError](err); ok {
		return &ExitError{Code: statusErr.StatusCode}
	}
	return err
}
