package cmd

import (
	"github.com/spf13/cobra"
)

func newDownCmd() *cobra.Command {
	downCmd := &cobra.Command{
		Use:   "down",
		Short: "Tear down the compose project for this worktree",
		Long: `Tears down the forked compose project for the current worktree, removing its
containers, images and volumes. Run this when you are done or need a clean
environment.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient(cmd)
			if err != nil {
				return err
			}
			return client.Down(cmd.Context())
		},
	}
	return downCmd
}

func init() {
	register(newDownCmd)
}
