package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtime"
)

// homeDirVolume resolves the directory backing the active profile's home
// volume when the command's args reference the home volume and it lives in
// a directory (home_volume dir mode). It returns "" when the operation
// should go through the engine's named-volume path instead.
func homeDirVolume(wsRoot string, args []string) string {
	prof, _, err := resolveContext(wsRoot, nil)
	if err != nil || prof == nil || prof.HomeMode != "isolated" {
		return ""
	}
	dir := prof.HomeVolumeDir()
	if dir == "" {
		return ""
	}
	if len(args) > 0 && args[0] != config.HomeVolumeName(prof.ContainerName) {
		return ""
	}
	if _, err := os.Stat(dir); err != nil {
		return ""
	}
	return dir
}

// newVolumeCommand builds `ws volume` and its list/backup/restore/rm subcommands.
func newVolumeCommand(wsRoot string) *cobra.Command {
	volumeCmd := &cobra.Command{
		Use:     "volume",
		Aliases: []string{"vol", "volumes"},
		Short:   "Inspect, list, backup, and restore container persistent volumes",
	}

	volumeListCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List container persistent volumes",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			vols, err := runtime.ListVolumes(host.RuntimeBin, host.RuntimeName)
			if err != nil {
				return err
			}
			if len(vols) == 0 && homeDirVolume(wsRoot, nil) == "" {
				fmt.Println("[ws] No volumes found.")
				return nil
			}
			fmt.Printf("%-32s  %-10s  %s\n", "VOLUME NAME", "DRIVER", "MOUNTPOINT")
			for _, v := range vols {
				driver := v.Driver
				if driver == "" {
					driver = "local"
				}
				fmt.Printf("%-32s  %-10s  %s\n", v.Name, driver, v.Mountpoint)
			}
			// The dir-mode home volume is a plain directory, invisible to
			// the engine listing — show it so `ws volume list` stays the
			// single place that answers "where is my home data".
			if dir := homeDirVolume(wsRoot, nil); dir != "" {
				fmt.Printf("%-32s  %-10s  %s\n", filepath.Base(dir), "dir", dir)
			}
			return nil
		},
	}
	volumeCmd.AddCommand(volumeListCmd)

	volumeBackupCmd := &cobra.Command{
		Use:   "backup [volume-name] [output.tar.gz]",
		Short: "Backup volume contents to a compressed tar archive (defaults to active profile's home volume)",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			volName := ""
			if len(args) > 0 {
				volName = args[0]
			} else {
				prof, _, pErr := resolveContext(wsRoot, nil)
				if pErr == nil && prof != nil {
					volName = config.HomeVolumeName(prof.ContainerName)
				}
			}
			if volName == "" {
				return fmt.Errorf("no volume specified and no home volume could be inferred — pass a volume name explicitly (see 'ws volume list')")
			}
			outPath := fmt.Sprintf("%s-backup-%s.tar.gz", volName, time.Now().Format("20060102-150405"))
			if len(args) > 1 {
				outPath = args[1]
			}
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			fmt.Printf("[ws] Backing up volume %s to %s...\n", volName, outPath)
			if dir := homeDirVolume(wsRoot, args); dir != "" {
				if err := runtime.BackupDir(dir, outPath); err != nil {
					return fmt.Errorf("volume backup failed: %w", err)
				}
			} else if err := runtime.BackupVolume(host.RuntimeBin, host.RuntimeName, volName, outPath); err != nil {
				return fmt.Errorf("volume backup failed: %w", err)
			}
			fmt.Printf("[ws] Volume %s backed up successfully to %s\n", volName, outPath)
			return nil
		},
	}
	volumeCmd.AddCommand(volumeBackupCmd)

	volumeRestoreCmd := &cobra.Command{
		Use:   "restore <volume-name|backup.tar.gz> [backup.tar.gz]",
		Short: "Restore archive contents into a volume (if 1 arg given, restores into active profile's home volume)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var volName, inPath string
			if len(args) == 2 {
				volName = args[0]
				inPath = args[1]
			} else {
				inPath = args[0]
				prof, _, pErr := resolveContext(wsRoot, nil)
				if pErr == nil && prof != nil {
					volName = config.HomeVolumeName(prof.ContainerName)
				}
				if volName == "" {
					return fmt.Errorf("no volume name specified and no home volume could be inferred — pass a volume name explicitly (see 'ws volume list')")
				}
			}
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			fmt.Printf("[ws] Restoring volume %s from %s...\n", volName, inPath)
			// args[0] is a volume name only in the two-arg form; in the
			// one-arg form it is the archive and the target is the home.
			var dirArgs []string
			if len(args) == 2 {
				dirArgs = args
			}
			if dir := homeDirVolume(wsRoot, dirArgs); dir != "" {
				if err := runtime.RestoreDir(inPath, dir); err != nil {
					return fmt.Errorf("volume restore failed: %w", err)
				}
			} else if err := runtime.RestoreVolume(host.RuntimeBin, host.RuntimeName, volName, inPath); err != nil {
				return fmt.Errorf("volume restore failed: %w", err)
			}
			fmt.Printf("[ws] Volume %s restored successfully from %s\n", volName, inPath)
			return nil
		},
	}
	volumeCmd.AddCommand(volumeRestoreCmd)

	volumeRmCmd := &cobra.Command{
		Use:     "rm <volume-name>",
		Aliases: []string{"remove"},
		Short:   "Delete a persistent volume (warns before deleting)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			volName := args[0]
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			if dir := homeDirVolume(wsRoot, args); dir != "" {
				if stdinIsTerminal() {
					confirmed, pErr := promptYesNo(fmt.Sprintf("[ws] Permanently delete home volume data at %s? This cannot be undone. [y/N] ", dir))
					if pErr != nil {
						return pErr
					}
					if !confirmed {
						fmt.Println("[ws] Volume removal canceled; nothing deleted.")
						return nil
					}
				}
				fmt.Printf("[ws] Removing volume data at %s...\n", dir)
				if err := os.RemoveAll(dir); err != nil {
					return fmt.Errorf("deleting home volume data at %s: %w", dir, err)
				}
				fmt.Printf("[ws] Volume data at %s deleted.\n", dir)
				return nil
			}
			if stdinIsTerminal() {
				confirmed, pErr := promptYesNo(fmt.Sprintf("[ws] Permanently delete volume %s? This bypasses storage trash and cannot be undone. [y/N] ", volName))
				if pErr != nil {
					return pErr
				}
				if !confirmed {
					fmt.Println("[ws] Volume removal canceled; nothing deleted.")
					return nil
				}
			}
			fmt.Printf("[ws] Removing volume %s...\n", volName)
			return runtime.RemoveVolume(host.RuntimeBin, host.RuntimeName, volName, true)
		},
	}
	volumeCmd.AddCommand(volumeRmCmd)

	volumePathCmd := &cobra.Command{
		Use:   "path [volume-name]",
		Short: "Print the host filesystem directory path of a volume",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			targetVol := ""
			if len(args) > 0 {
				targetVol = args[0]
			} else {
				prof, _, pErr := resolveContext(wsRoot, nil)
				if pErr == nil && prof != nil {
					targetVol = config.HomeVolumeName(prof.ContainerName)
				}
			}
			if targetVol == "" {
				return fmt.Errorf("no volume specified and no home volume could be inferred — pass a volume name explicitly (see 'ws volume list')")
			}
			if dir := homeDirVolume(wsRoot, args); dir != "" {
				fmt.Println(dir)
				return nil
			}
			mountpoint := runtime.InspectVolumeMountpoint(host.RuntimeBin, host.RuntimeName, targetVol, host.HomeDir)
			if mountpoint != "" {
				fmt.Println(mountpoint)
				return nil
			}
			return fmt.Errorf("volume %s not found or has no active mountpoint", targetVol)
		},
	}
	volumeCmd.AddCommand(volumePathCmd)

	volumeBackupsCmd := &cobra.Command{
		Use:     "backups [directory]",
		Aliases: []string{"list-backups"},
		Short:   "List existing volume backup archives (.tar.gz)",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			searchDirs := []string{wsRoot, filepath.Join(wsRoot, ".ws", "backups")}
			if len(args) > 0 {
				searchDirs = []string{args[0]}
			}

			type archiveEntry struct {
				Path     string
				Size     int64
				Modified time.Time
			}
			var entries []archiveEntry
			seen := make(map[string]bool)

			for _, d := range searchDirs {
				files, err := os.ReadDir(d)
				if err != nil {
					continue
				}
				for _, f := range files {
					if f.IsDir() || !strings.HasSuffix(f.Name(), ".tar.gz") {
						continue
					}
					name := f.Name()
					if strings.Contains(name, "-home-backup-") || strings.Contains(name, "-volume-") || strings.Contains(name, "backup") {
						fullPath := filepath.Join(d, name)
						if seen[fullPath] {
							continue
						}
						seen[fullPath] = true
						info, sErr := f.Info()
						if sErr == nil {
							entries = append(entries, archiveEntry{
								Path:     fullPath,
								Size:     info.Size(),
								Modified: info.ModTime(),
							})
						}
					}
				}
			}

			if len(entries) == 0 {
				fmt.Println("[ws] No volume backup archives found.")
				return nil
			}

			fmt.Printf("%-50s  %-10s  %s\n", "ARCHIVE", "SIZE", "MODIFIED")
			for _, e := range entries {
				sizeMB := float64(e.Size) / (1024 * 1024)
				sizeStr := fmt.Sprintf("%.2f MB", sizeMB)
				if e.Size < 1024*1024 {
					sizeStr = fmt.Sprintf("%.1f KB", float64(e.Size)/1024)
				}
				fmt.Printf("%-50s  %-10s  %s\n", e.Path, sizeStr, e.Modified.Format("2006-01-02 15:04:05"))
			}
			return nil
		},
	}
	volumeCmd.AddCommand(volumeBackupsCmd)

	return volumeCmd
}
