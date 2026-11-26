package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"ws/internal/runtime"
)

// newStopCommand builds `ws stop`.
func newStopCommand(wsRoot string) *cobra.Command {
	stopCmd := &cobra.Command{
		Use:   "stop [profile]",
		Short: "Stop the running workspace container",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}
			st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
			if err != nil {
				return err
			}
			if !st.Exists {
				fmt.Printf("[ws] Container %s does not exist — nothing to stop.\n", prof.ContainerName)
				return nil
			}
			if !st.Running {
				fmt.Printf("[ws] Container %s is not running (status: %s).\n", prof.ContainerName, st.Status)
				return nil
			}
			fmt.Printf("[ws] Stopping container %s...\n", prof.ContainerName)
			return runtime.StopContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
		},
	}
	return stopCmd
}
