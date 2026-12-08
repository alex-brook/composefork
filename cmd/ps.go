package cmd

import (
	"github.com/spf13/cobra"
)

func newPsCmd() *cobra.Command {
	psCmd := &cobra.Command{
		Use:   "ps",
		Short: "List this worktree's services and their ports",
		Long: `Lists the services for the current worktree's project, showing each service's
state, health and dynamically assigned host ports. Because ports are assigned
dynamically at "up" time, use this to find which host ports your services are
reachable on.

Exited services stay listed, so a crashed service shows as an exited row rather
than silently dropping out of the table.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient(cmd)
			if err != nil {
				return err
			}
			status, err := client.Ps(cmd.Context())
			if err != nil {
				return err
			}
			printStatus(cmd.OutOrStdout(), status)
			return nil
		},
	}
	return psCmd
}

func init() {
	register(newPsCmd)
}
