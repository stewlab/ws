package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	spodcli "github.com/stewlab/spod/pkg/cli"
	"github.com/stewlab/spod/pkg/engine"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/runtime"
)

// newCleanCommand builds `ws clean`.
func newCleanCommand(wsRoot string) *cobra.Command {
	var cleanKeepImage bool
	var cleanTrash bool
	var force bool
	cleanCmd := &cobra.Command{
		Use:     "clean [profile]",
		Aliases: []string{"prune"},
		Short:   "Remove the container, its image, cached template exports, and optionally storage trash",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}
			d, err := osinfo.Get(prof.OS)
			if err != nil {
				return err
			}
			imageTag := prof.ImageName

			var e *engine.Engine
			var trashItems []engine.TrashItem
			var trashSize int64
			if cleanTrash {
				var eErr error
				e, eErr = engine.New("")
				if eErr != nil {
					return fmt.Errorf("initializing spod engine for trash cleanup: %w", eErr)
				}
				trashItems, eErr = e.ListTrash()
				if eErr != nil {
					return fmt.Errorf("listing storage trash: %w", eErr)
				}
				for _, it := range trashItems {
					trashSize += it.Size
				}

				if len(trashItems) > 0 && !force {
					if !stdinIsTerminal() {
						return fmt.Errorf("global storage trash contains %d item(s); re-run with --force to purge permanently", len(trashItems))
					}
					promptMsg := fmt.Sprintf("[ws] Permanently purge %d item(s) (%s) from global spod storage trash (%s)? This cannot be undone. [y/N] ",
						len(trashItems), spodcli.HumanBytes(trashSize), filepath.Join(e.Root, "trash"))
					confirmed, pErr := promptYesNo(promptMsg)
					if pErr != nil {
						return pErr
					}
					if !confirmed {
						fmt.Println("[ws] Clean operation canceled; nothing removed.")
						return nil
					}
				}
			}

			fmt.Printf("[ws] Cleaning container %s...\n", prof.ContainerName)
			_ = runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, true)
			if err := config.DeleteState(wsRoot, prof.Name); err != nil {
				fmt.Fprintf(os.Stderr, "[ws] Warning: could not clear run state: %v\n", err)
			}

			if !cleanKeepImage {
				fmt.Printf("[ws] Removing image %s...\n", imageTag)
				if err := runtime.RemoveImage(host.RuntimeBin, host.RuntimeName, imageTag, true); err != nil {
					fmt.Printf("[ws] Image %s not removed (may not exist): %v\n", imageTag, err)
				}
			}

			// Cached template exports from ResolveContainerfilePath.
			_ = os.RemoveAll(filepath.Join(os.TempDir(), "ws-templates", d.ID))

			if cleanTrash && e != nil && len(trashItems) > 0 {
				count, freed, cErr := e.CleanTrash(0)
				if cErr != nil {
					return fmt.Errorf("purging storage trash: %w", cErr)
				}
				fmt.Printf("[ws] Purged %d item(s) from storage trash (freed %s).\n", count, spodcli.HumanBytes(freed))
			}

			fmt.Printf("[ws] Cleaned %s.\n", prof.ContainerName)
			return nil
		},
	}
	cleanCmd.Flags().BoolVar(&cleanKeepImage, "keep-image", false, "Keep the container image (only remove the container)")
	cleanCmd.Flags().BoolVar(&cleanTrash, "trash", false, "Also purge discarded resources from storage trash")
	cleanCmd.Flags().BoolVarP(&force, "force", "f", false, "Confirm removal and trash purge without interactive prompt")
	return cleanCmd
}
