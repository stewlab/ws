package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	spodcli "github.com/stewlab/spod/pkg/cli"

	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/ui"
)

// newRmCommand builds `ws rm [profile]`.
func newRmCommand(wsRoot string) *cobra.Command {
	var force bool
	var purgeVolumes bool
	rmCmd := &cobra.Command{
		Use:     "rm [profile]",
		Aliases: []string{"trash", "remove"},
		Short:   "Stop and remove the workspace container (retained in storage trash for spod)",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}

			// Reject non-recoverable backends if user explicitly asked for 'ws trash'
			if cmd.CalledAs() == "trash" && host.RuntimeName != "spod" {
				return fmt.Errorf("recoverable trash retention is only supported with the 'spod' runtime backend (%s permanently deletes containers without trash retention; use 'ws rm' or 'ws clean')", host.RuntimeName)
			}

			// Check container status
			st, sErr := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
			if sErr != nil {
				return fmt.Errorf("inspecting container %q: %w", prof.ContainerName, sErr)
			}
			if !st.Exists {
				fmt.Printf("[ws] Container %q does not exist.\n", prof.ContainerName)
				_ = config.DeleteState(wsRoot, prof.Name)
				return purgeHomeVolumeAfterRemoval(wsRoot, prof, host, purgeVolumes)
			}

			if st.Running && !force {
				return fmt.Errorf("container %q is running (use --force or -f to stop and remove)", prof.ContainerName)
			}

			if st.Running && force {
				fmt.Printf("[ws] Stopping container %q...\n", prof.ContainerName)
				if err := runtime.StopContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName); err != nil {
					return fmt.Errorf("stopping container %q: %w", prof.ContainerName, err)
				}
			}

			fmt.Printf("[ws] Removing container %q...\n", prof.ContainerName)
			if err := runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, force); err != nil {
				return fmt.Errorf("removing container %q: %w", prof.ContainerName, err)
			}

			if err := config.DeleteState(wsRoot, prof.Name); err != nil {
				return fmt.Errorf("container %q removed, but failed to update run state: %w", prof.ContainerName, err)
			}

			if err := purgeHomeVolumeAfterRemoval(wsRoot, prof, host, purgeVolumes); err != nil {
				return err
			}

			if host.RuntimeName == "spod" {
				fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Removed container %q (retained in storage trash). Run 'ws run' to recreate.", prof.ContainerName)))
			} else {
				fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Removed container %q. Run 'ws run' to recreate.", prof.ContainerName)))
			}
			return nil
		},
	}
	rmCmd.Flags().BoolVarP(&force, "force", "f", false, "Stop container first if running")
	rmCmd.Flags().BoolVar(&purgeVolumes, "volumes", false, "Also permanently delete the workspace's home volume data (warns before deleting)")
	return rmCmd
}

// purgeHomeVolumeAfterRemoval handles home volume data left behind by a
// removal. The default keeps it — `ws run` remounts the same data into the
// recreated container — and says where it lives; --volumes opts into
// deleting it, guarded by a warning: interactively a [y/N] prompt, in
// scripts the flag itself is the consent.
func purgeHomeVolumeAfterRemoval(wsRoot string, prof *config.ResolvedProfile, host *runtime.HostInfo, purge bool) error {
	if prof.HomeMode != "isolated" {
		return nil
	}
	volName := config.HomeVolumeName(prof.ContainerName)
	if dir := prof.HomeVolumeDir(); dir != "" {
		if _, err := os.Stat(dir); err != nil {
			return nil // no dir-mode data on disk
		}
		if !purge {
			fmt.Println(ui.Hint.Render(fmt.Sprintf(
				"[ws] Home volume data kept at %s — 'ws run' will reuse it; delete it with 'ws rm --volumes' when you are done with this workspace.",
				dir)))
			return nil
		}
		size := dirSize(dir)
		if stdinIsTerminal() {
			confirmed, pErr := promptYesNo(fmt.Sprintf(
				"[ws] Permanently delete home volume data at %s (%s)? This cannot be undone. [y/N] ",
				dir, spodcli.HumanBytes(size)))
			if pErr != nil {
				return pErr
			}
			if !confirmed {
				fmt.Println(ui.Hint.Render(fmt.Sprintf("[ws] Home volume data kept at %s.", dir)))
				return nil
			}
		} else {
			fmt.Println(ui.Warn.Render(fmt.Sprintf(
				"[ws] Permanently deleting home volume data at %s (%s) — this cannot be undone.",
				dir, spodcli.HumanBytes(size))))
		}
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("deleting home volume data at %s: %w", dir, err)
		}
		fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Deleted home volume data at %s.", dir)))
		return nil
	}

	// Engine-managed named volume.
	if !runtime.VolumeExists(host.RuntimeBin, host.RuntimeName, volName) {
		return nil
	}
	if !purge {
		fmt.Println(ui.Hint.Render(fmt.Sprintf(
			"[ws] Home volume %s kept (managed by %s) — 'ws run' will reuse it; delete it with 'ws rm --volumes'.",
			volName, host.RuntimeName)))
		return nil
	}
	if stdinIsTerminal() {
		confirmed, pErr := promptYesNo(fmt.Sprintf(
			"[ws] Permanently delete home volume %s (managed by %s)? This bypasses storage trash and cannot be undone. [y/N] ",
			volName, host.RuntimeName))
		if pErr != nil {
			return pErr
		}
		if !confirmed {
			fmt.Println(ui.Hint.Render(fmt.Sprintf("[ws] Home volume %s kept.", volName)))
			return nil
		}
	} else {
		fmt.Println(ui.Warn.Render(fmt.Sprintf(
			"[ws] Permanently deleting home volume %s (managed by %s) — this bypasses storage trash and cannot be undone.",
			volName, host.RuntimeName)))
	}
	if err := runtime.RemoveVolume(host.RuntimeBin, host.RuntimeName, volName, true); err != nil {
		return fmt.Errorf("deleting home volume %s: %w", volName, err)
	}
	fmt.Println(ui.Ok.Render(fmt.Sprintf("[ws] ✓ Deleted home volume %s.", volName)))
	return nil
}

// dirSize sums the bytes of every regular file under dir.
func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries just go uncounted
		}
		if info, infoErr := d.Info(); infoErr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}
