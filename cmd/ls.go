package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newLsCmd() *cobra.Command {
	lsCmd := &cobra.Command{
		Use:   "ls",
		Short: "List forked projects across all worktrees",
		Long: `Lists all forked compose projects on this machine, across every repository.
Unlike "composefork ps", it is not scoped to the current worktree or project.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newClient(cmd)
			if err != nil {
				return err
			}
			forks, err := client.Ls(cmd.Context())
			if err != nil {
				return err
			}
			for _, fork := range forks {
				fmt.Fprintln(cmd.OutOrStdout(), fork.Project)
			}
			return nil
		},
	}
	return lsCmd
}

func init() {
	register(newLsCmd)
}
