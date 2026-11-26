package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/template"
)

// newTemplateCommand builds `ws template` and its export/list subcommands.
func newTemplateCommand(wsRoot string) *cobra.Command {
	templateCmd := &cobra.Command{
		Use:     "template",
		Aliases: []string{"eject"},
		Short:   "Manage and export embedded Containerfiles, configs, and kiosk scripts",
	}

	var templateOutDir string
	var templateCategory string
	var templateOverwrite bool

	templateExportCmd := &cobra.Command{
		Use:   "export [category] [destination-dir]",
		Short: "Export/eject embedded templates to a directory for manual editing",
		Long: `Export embedded templates to a directory on disk.
Category can be: all, config, common, images, os, kvm, an OS id (arch,
ubuntu, fedora, alpine, freebsd), a profile-template name (server, native,
desktop), or a KVM image name (backup-tools) — see ` + "`ws template list`" + `.
Target directory can be a relative or full path (defaults to ./.ws/container).

Examples:
  ws template export all ./.ws/container
  ws template export arch ./my-arch
  ws template export config ./.ws/config.toml
  ws template export dev ./.ws`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cat := templateCategory
			dest := templateOutDir

			if len(args) > 0 {
				cat = args[0]
			}
			if len(args) > 1 {
				dest = args[1]
			}
			if dest == "" {
				dest = ".ws/container"
			}

			resolvedDest := config.ResolveFilePath(dest, wsRoot)
			files, err := template.Export(template.ExportOptions{
				TargetDir: resolvedDest,
				Category:  cat,
				Overwrite: templateOverwrite,
			})
			if err != nil {
				return err
			}
			fmt.Printf("[ws/template] Successfully exported %d files (%s) to %s\n", len(files), cat, resolvedDest)
			for _, f := range files {
				fmt.Printf("  -> %s\n", f)
			}
			return nil
		},
	}
	templateExportCmd.Flags().StringVarP(&templateOutDir, "out", "o", ".ws/container", "Destination directory")
	templateExportCmd.Flags().StringVarP(&templateCategory, "category", "c", "all", "Category: all, config, common, images, os, kvm, arch, ubuntu, fedora, alpine, freebsd, runtimes, a profile name (minimal, dev, rust, python, server, desktop), or a KVM image name (backup-tools)")
	templateExportCmd.Flags().BoolVarP(&templateOverwrite, "force", "f", true, "Overwrite existing files")
	templateCmd.AddCommand(templateExportCmd)

	templateListCmd := &cobra.Command{
		Use:   "list",
		Short: "List all embedded template files",
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := template.List()
			if err != nil {
				return err
			}
			fmt.Printf("Embedded Templates (%d files):\n", len(list))
			for _, t := range list {
				fmt.Printf("  [%-15s] %-30s (%d bytes)\n", t.Category, t.RelPath, t.Size)
			}
			return nil
		},
	}
	templateCmd.AddCommand(templateListCmd)
	return templateCmd
}
