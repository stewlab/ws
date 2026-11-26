package cli

import (
	"github.com/spf13/cobra"

	"ws/internal/tui"
)

// newTUICommand builds the `ws tui` launcher.
func newTUICommand(wsRoot string) *cobra.Command {
	tuiCmd := &cobra.Command{
		Use:     "tui",
		Aliases: []string{"ui"},
		Short:   "Launch the interactive Terminal UI (dashboard, operating systems, templates)",
		RunE: func(cmd *cobra.Command, args []string) error {
			action, err := tui.LaunchTUI(wsRoot, flagProfile, buildVersion(), spodVersion)
			if err != nil {
				return err
			}
			if action == "run" {
				return executeRun(wsRoot, cmd, nil, false)
			} else if action == "recreate" {
				flagRecreate = true
				return executeRun(wsRoot, cmd, nil, false)
			}
			return nil
		},
	}
	return tuiCmd
}
