package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/stewlab/spod/pkg/engine"

	"ws/internal/config"
	"ws/internal/runtime"
)

// addStorageCommand wires the storage backup/restore surface. It archives
// the embedded spod store (images, containers, volumes) into the
// workspace's .ws/backups directory — or a user-supplied one — and states
// every location plainly.
func addStorageCommand(rootCmd *cobra.Command, wsRoot string) {
	var restoreForce bool
	var restoreRoot string

	storageCmd := &cobra.Command{
		Use:   "storage",
		Short: "Back up and restore the embedded engine's container storage",
		Long: `Back up and restore the embedded spod store: images, container state
(metadata and root filesystems), and named volumes. Trash, runtime
sockets, and logs are excluded — the backup is the safety net.

Backups land in <workspace>/.ws/backups unless a directory is given.
External runtime modules manage their own storage;
this command covers the embedded spod engine.`,
	}

	backup := &cobra.Command{
		Use:   "backup [directory]",
		Short: "Archive the container storage (images, containers, volumes) to a .tar.gz",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			if host.RuntimeName != "spod" {
				return fmt.Errorf("storage backup archives the embedded spod store; the active runtime is %s, which manages its own storage", host.RuntimeName)
			}
			store, err := engine.New("")
			if err != nil {
				return err
			}

			destDir := ".ws/backups"
			if len(args) > 0 {
				destDir = args[0]
			}
			destDir = config.ResolveFilePath(destDir, wsRoot)
			if err := os.MkdirAll(destDir, 0755); err != nil {
				return err
			}
			dest := filepath.Join(destDir, fmt.Sprintf("ws-storage-%s.tar.gz", time.Now().Format("20060102-150405")))

			out, err := os.Create(dest)
			if err != nil {
				return err
			}
			fmt.Printf("[ws] Backing up spod store %s (images, containers, volumes) to %s...\n", store.Root, dest)
			files, unreadable, err := runtime.ArchiveStorage(store.Root, out)
			closeErr := out.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			info, err := os.Stat(dest)
			if err != nil {
				return err
			}
			if files == 0 {
				fmt.Println("[ws] Note: the store is empty; the archive contains no entries.")
			}
			fmt.Printf("[ws] Backed up %d files (%.1f MiB) to %s\n", files, float64(info.Size())/(1024*1024), dest)
			if unreadable > 0 {
				fmt.Printf("[ws] Skipped %d unreadable entries (uid-mapped container files); restore those containers' layers by recreating them\n", unreadable)
			}
			fmt.Printf("[ws] Restore later with: ws storage restore %s\n", dest)
			return nil
		},
	}

	restore := &cobra.Command{
		Use:   "restore <archive>",
		Short: "Restore container storage from a storage backup archive",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			archive := args[0]
			if _, err := os.Stat(archive); err != nil {
				return fmt.Errorf("opening archive %s: %w", archive, err)
			}
			_, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			if host.RuntimeName != "spod" {
				return fmt.Errorf("storage restore writes the embedded spod store; the active runtime is %s, which manages its own storage", host.RuntimeName)
			}
			store, err := engine.New(restoreRoot)
			if err != nil {
				return err
			}

			// Restoring over a populated store replaces container and image
			// state; that needs consent or an explicit flag.
			if !restoreForce {
				populated, err := storePopulated(store)
				if err != nil {
					return err
				}
				if populated {
					if !stdinIsTerminal() {
						return fmt.Errorf("store %s already holds containers or images; re-run with --force to overwrite it", store.Root)
					}
					confirmed, err := promptYesNo(fmt.Sprintf("[ws] Restoring replaces the contents of %s (images, containers, volumes). Continue? [y/N] ", store.Root))
					if err != nil {
						return err
					}
					if !confirmed {
						fmt.Println("[ws] Restore cancelled; nothing was changed.")
						return nil
					}
				}
			}

			in, err := os.Open(archive)
			if err != nil {
				return err
			}
			defer in.Close()
			fmt.Printf("[ws] Restoring spod store %s from %s...\n", store.Root, archive)
			files, skipped, err := runtime.RestoreStorage(in, store.Root)
			if err != nil {
				return err
			}
			fmt.Printf("[ws] Restored %d files into %s\n", files, store.Root)
			if skipped > 0 {
				fmt.Printf("[ws] Skipped %d device/fifo nodes; the runtime recreates /dev at container start\n", skipped)
			}
			return nil
		},
	}
	restore.Flags().BoolVar(&restoreForce, "force", false, "Overwrite a store that already holds containers or images")
	restore.Flags().StringVar(&restoreRoot, "root", "", "Restore into this store directory instead of the active one (absolute path)")

	storageCmd.AddCommand(backup, restore)
	rootCmd.AddCommand(storageCmd)
}

// storePopulated reports whether the store holds any images, containers,
// or volumes — the state a restore would replace.
func storePopulated(store *engine.Engine) (bool, error) {
	for _, dir := range runtime.StorageBackupDirs {
		entries, err := os.ReadDir(filepath.Join(store.Root, dir))
		if err != nil {
			return false, err
		}
		if len(entries) > 0 {
			return true, nil
		}
	}
	return false, nil
}
