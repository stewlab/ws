package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newVersionCommand builds `ws version`.
func newVersionCommand(wsRoot string) *cobra.Command {
	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Print detailed version information",
		Run: func(cmd *cobra.Command, args []string) {
			out := collectVersionInfo().table()
			if spodVersion != "" {
				out += fmt.Sprintf("%-14s%s\n", "spod:", spodVersion)
			}
			fmt.Print(out)
		},
	}
	return versionCmd
}
