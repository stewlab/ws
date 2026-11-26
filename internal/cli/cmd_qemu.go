package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/qemu"
	"ws/internal/runtime"
)

// newQemuCommand builds `ws qemu` and its status/setup-rootfs subcommands.
func newQemuCommand(wsRoot string) *cobra.Command {
	qemuCmd := &cobra.Command{
		Use:   "qemu",
		Short: "Inspect and manage rootless QEMU user-mode sysroots",
	}
	qemuStatusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show QEMU foreign architecture sysroot status",
		RunE: func(cmd *cobra.Command, args []string) error {
			hostArch := qemu.HostArch()
			activeOS := config.DefaultConfig().Defaults.OS
			if cfg, err := config.Load(flagConfigPath, wsRoot); err == nil {
				if prof, err := cfg.Resolve(flagProfile); err == nil && prof.OS != "" {
					activeOS = prof.OS
				}
			}

			fmt.Printf("Host architecture: %s (native)\n\n", hostArch)
			seen := make(map[string]bool)
			for _, arch := range qemu.ForeignArches(hostArch) {
				cacheDir, _ := qemu.SysrootCacheDir(activeOS, arch)
				if cacheDir != "" {
					seen[cacheDir] = true
				}
				exists := qemu.SysrootExists(cacheDir)
				status := "Not Installed"
				if exists {
					status = "Installed & Ready"
				}
				fmt.Printf("• %s (%s):\n", arch, activeOS)
				fmt.Printf("  Status: %s\n", status)
				fmt.Printf("  Path:   %s\n\n", cacheDir)
			}

			if installed, err := qemu.DiscoverSysroots(); err == nil {
				for _, sr := range installed {
					if seen[sr.Path] {
						continue
					}
					status := "Not Ready (incomplete)"
					if sr.Ready {
						status = "Installed & Ready"
					}
					fmt.Printf("• %s (%s) [additional]:\n", sr.Arch, sr.OS)
					fmt.Printf("  Status: %s\n", status)
					fmt.Printf("  Path:   %s\n\n", sr.Path)
				}
			}
			return nil
		},
	}
	qemuCmd.AddCommand(qemuStatusCmd)

	qemuSetupCmd := &cobra.Command{
		Use:   "setup-rootfs [arch] [os]",
		Short: "Pull foreign image and extract sysroot for QEMU",
		RunE: func(cmd *cobra.Command, args []string) error {
			prof, host, err := resolveContext(wsRoot, nil)
			if err != nil {
				return err
			}
			targetArch := ""
			if len(args) > 0 {
				targetArch = args[0]
			} else if foreign := qemu.ForeignArches(qemu.HostArch()); len(foreign) > 0 {
				targetArch = foreign[0]
			}
			targetOS := prof.OS
			if targetOS == "" {
				targetOS = config.DefaultConfig().Defaults.OS
			}
			if len(args) > 1 {
				targetOS = args[1]
			}
			if host.RuntimeName == "spod" || !runtime.CapsForHost(host).Bool("multi_arch") {
				return fmt.Errorf("runtime %q does not support foreign-arch sysroots (requires a multi-arch runtime module — see `ws runtime list`)", host.RuntimeName)
			}
			cacheDir, err := qemu.SysrootCacheDir(targetOS, targetArch)
			if err != nil {
				return err
			}
			platformFlags := runtime.PlatformFlagsFor(host, targetArch)
			return qemu.SetupForeignSysroot(host.RuntimeBin, platformFlags, targetOS, targetArch, cacheDir)
		},
	}
	qemuCmd.AddCommand(qemuSetupCmd)
	return qemuCmd
}
