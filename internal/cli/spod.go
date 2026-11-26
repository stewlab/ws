package cli

import (
	"github.com/spf13/cobra"

	spodcli "github.com/stewlab/spod/pkg/cli"
)

// initSpod registers the embedded engine's CLI on every platform: image
// and store management work everywhere; container lifecycle is Linux-only
// and reports that honestly from inside spod.
func initSpod(rootCmd *cobra.Command) {
	rootCmd.AddCommand(spodcli.NewCommand())
}
