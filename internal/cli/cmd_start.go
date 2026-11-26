package cli

import (
	"github.com/spf13/cobra"
)

// newStartCommand builds `ws start` (run with detach).
func newStartCommand(wsRoot string) *cobra.Command {
	startCmd := &cobra.Command{
		Use:   "start [profile]",
		Short: "Start container in the background without attaching",
		RunE: func(cmd *cobra.Command, args []string) error {
			flagDetach = true
			return executeRun(wsRoot, cmd, args, false)
		},
	}
	setupRunFlags(startCmd)
	return startCmd
}
