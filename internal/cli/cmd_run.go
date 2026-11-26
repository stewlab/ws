package cli

import (
	"github.com/spf13/cobra"
)

// newRunCommand builds `ws run`, the start-or-attach lifecycle.
func newRunCommand(wsRoot string) *cobra.Command {
	runCmd := &cobra.Command{
		Use:   "run [profile] [-- command...]",
		Short: "Start or attach to a container workspace session",
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeRun(wsRoot, cmd, args, false)
		},
	}
	setupRunFlags(runCmd)
	return runCmd
}
