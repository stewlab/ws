package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/ui"
)

// newRenameCommand builds `ws rename`.
func newRenameCommand(wsRoot string) *cobra.Command {
	renameCmd := &cobra.Command{
		Use:   "rename NEW_NAME [profile]",
		Short: "Rename the workspace container and update the configuration",
		Long: `Rename the workspace container and update the configuration.

The container must be stopped. Its volumes, logs, and state move to the new
name, and container_name in the active profile is updated so subsequent
ws commands use it.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			newName := args[0]
			if newName == prof.ContainerName {
				return nil
			}
			if err := runtime.RenameContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, newName); err != nil {
				return err
			}
			// The home volume follows the container name: rename it too, or
			// status -j (which derives <container>-home) points at a volume
			// that no longer holds the data, and the next recreate starts
			// from an empty home (campaign finding M-5). Dir-mode homes are
			// plain directories, so the rename works on every runtime.
			if prof.HomeMode == "" || prof.HomeMode == "isolated" {
				if dir := prof.HomeVolumeDir(); dir != "" {
					newDir := filepath.Join(filepath.Dir(dir), config.HomeVolumeName(newName))
					if err := os.Rename(dir, newDir); err != nil {
						fmt.Fprintln(os.Stderr, ui.Warn.Render(fmt.Sprintf(
							"[ws] could not rename home volume directory %s to %s: %v — home data stays under the old directory name",
							dir, newDir, err)))
					}
				} else if host.RuntimeName != "spod" {
					oldVolume, newVolume := config.HomeVolumeName(prof.ContainerName), config.HomeVolumeName(newName)
					if err := runtime.RenameVolume(host.RuntimeBin, host.RuntimeName, oldVolume, newVolume); err != nil {
						fmt.Fprintln(os.Stderr, ui.Warn.Render(fmt.Sprintf(
							"[ws] could not rename home volume %s to %s: %v — home data stays under the old volume name",
							oldVolume, newVolume, err)))
					}
				}
			}
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			cfg.Defaults.ContainerName = newName
			if prof.Name != "" && prof.Name != "default" {
				if p, ok := cfg.Profiles[prof.Name]; ok {
					p.ContainerName = newName
					cfg.Profiles[prof.Name] = p
				}
			}
			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}
			fmt.Printf("Renamed %s to %s; configuration updated at %s\n", prof.ContainerName, newName, savePath)
			return nil
		},
	}
	return renameCmd
}
