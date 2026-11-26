package cli

import (
	"github.com/spf13/cobra"
)

// newRecreateCommand builds `ws recreate`.
func newRecreateCommand(wsRoot string) *cobra.Command {
	recreateCmd := &cobra.Command{
		Use:   "recreate [profile]",
		Short: "Recreate container from image (drops container, keeps home volume)",
		RunE: func(cmd *cobra.Command, args []string) error {
			flagRecreate = true
			return executeRun(wsRoot, cmd, args, false)
		},
	}
	setupRunFlags(recreateCmd)
	return recreateCmd
}
