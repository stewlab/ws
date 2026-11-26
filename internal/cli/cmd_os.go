package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/qemu"
	"ws/internal/runtime"
	"ws/internal/template"
)

// newOSCommand builds `ws os` and its list/build/export subcommands.
func newOSCommand(wsRoot string) *cobra.Command {
	osCmd := &cobra.Command{
		Use:   "os",
		Short: "List, build, and export workspace OS images (OS modules from `os.toml` definitions)",
	}
	osListCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List supported operating systems and base images",
		Run: func(cmd *cobra.Command, args []string) {
			for _, d := range osinfo.List() {
				fmt.Printf("• %s (%s, %s)\n", d.Name, d.ID, d.Source)
				fmt.Printf("  Base Image:   %s\n", d.BaseImage)
				fmt.Printf("  Package Mgr:  %s\n", d.PackageManager)
				fmt.Printf("  Default Shell:%s\n", d.DefaultShell)
				fmt.Printf("  Supported:    %s\n\n", strings.Join(d.SupportedArches, ", "))
			}
		},
	}
	osCmd.AddCommand(osListCmd)

	var buildArch string
	osBuildCmd := &cobra.Command{
		Use:   "build [os]",
		Short: "Build an OS image from its Containerfile",
		RunE: func(cmd *cobra.Command, args []string) error {
			// One resolution for both the profile and the runtime: the
			// command must honor the configured runtime, not just flags.
			prof, host, rerr := resolveContext(wsRoot, nil)
			if rerr != nil {
				return rerr
			}
			osID := prof.OS
			if osID == "" {
				osID = config.DefaultConfig().Defaults.OS
			}
			if len(args) > 0 {
				osID = args[0]
			}
			if buildArch != "" {
				prof.Arch = qemu.NormalizeArch(buildArch)
			}
			d, err := osinfo.Get(osID)
			if err != nil {
				return err
			}

			cfPath, buildCtx, err := d.ResolveContainerfilePath(flagContainerfile, wsRoot)
			if err != nil {
				return err
			}
			return runtime.BuildOrPullImage(host.RuntimeBin, host.RuntimeName, cfPath, buildCtx, prof.ImageName, d.BaseImage, runtime.PlatformBuildArgs(host, prof)...)
		},
	}
	osBuildCmd.Flags().StringVar(&flagContainerfile, "containerfile", "", "Custom Containerfile path (full or relative)")
	osBuildCmd.Flags().StringVar(&buildArch, "arch", "", "Target architecture (native, x86_64/amd64, aarch64/arm64, riscv64)")
	osCmd.AddCommand(osBuildCmd)

	osBackupCmd := &cobra.Command{
		Use:        "backup [profile|os] [output.tar.gz]",
		Short:      "Backup an OS environment (deprecated: use 'ws volume backup')",
		Hidden:     true,
		Deprecated: "use 'ws volume backup' instead",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}
			outPath := fmt.Sprintf("%s-backup-%s.tar.gz", prof.ContainerName, time.Now().Format("20060102-150405"))
			if len(args) > 1 {
				outPath = args[1]
			}
			fmt.Printf("[ws] Backing up environment %s (%s) to %s...\n", prof.Name, prof.ContainerName, outPath)
			if err := runtime.BackupOS(host.RuntimeBin, host.RuntimeName, prof, outPath); err != nil {
				return fmt.Errorf("backup failed: %w", err)
			}
			fmt.Printf("[ws] Backup completed successfully: %s\n", outPath)
			return nil
		},
	}
	osCmd.AddCommand(osBackupCmd)

	osRestoreCmd := &cobra.Command{
		Use:        "restore <backup.tar.gz> [target-container-name]",
		Short:      "Restore an OS environment from a backup archive (deprecated: use 'ws volume restore')",
		Hidden:     true,
		Deprecated: "use 'ws volume restore' instead",
		Args:       cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			backupFile := args[0]
			var targetName string
			if len(args) > 1 {
				targetName = args[1]
			}
			prof, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			meta, err := runtime.RestoreOS(host.RuntimeBin, host.RuntimeName, prof, backupFile, targetName)
			if err != nil {
				return fmt.Errorf("restore failed: %w", err)
			}
			fmt.Printf("[ws] Restored environment %s (os: %s, home volume: %s)\n", meta.ContainerName, meta.OS, meta.VolumeName)
			fmt.Printf("[ws] You can now launch this environment with: ws run --os %s\n", meta.OS)
			return nil
		},
	}
	osCmd.AddCommand(osRestoreCmd)

	osExportCmd := &cobra.Command{
		Use:   "export [os] [target-dir]",
		Short: "Export embedded OS templates (Containerfile, packages.txt) to workspace for customization",
		RunE: func(cmd *cobra.Command, args []string) error {
			targetOS := config.DefaultConfig().Defaults.OS
			if cfg, err := config.Load(flagConfigPath, wsRoot); err == nil {
				if prof, err := cfg.Resolve(flagProfile); err == nil && prof.OS != "" {
					targetOS = prof.OS
				}
			}
			if len(args) > 0 {
				targetOS = args[0]
			}
			targetDir := filepath.Join(wsRoot, ".ws", "container")
			if len(args) > 1 {
				targetDir = args[1]
			}
			fmt.Printf("[ws] Exporting %s templates to %s...\n", targetOS, targetDir)
			exported, err := template.Export(template.ExportOptions{
				TargetDir: targetDir,
				Category:  targetOS,
				Overwrite: true,
			})
			if err != nil {
				return err
			}
			fmt.Printf("[ws] Exported %d files for %s.\n", len(exported), targetOS)
			fmt.Println("[ws] Edit packages.txt or Containerfile in the exported directory to customize this OS.")
			return nil
		},
	}
	osCmd.AddCommand(osExportCmd)
	return osCmd
}
