package cli

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtimemod"
	"ws/internal/template"
)

// newRuntimeCommand builds `ws runtime` and its list/info/export subcommands
// for container runtime modules (declarative runtime.toml definitions).
func newRuntimeCommand(wsRoot string) *cobra.Command {
	rtCmd := &cobra.Command{
		Use:     "runtime",
		Aliases: []string{"runtimes"},
		Short:   "Discover, inspect, and export container runtime modules",
	}

	var flagJSON bool
	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List discovered container runtime modules with their source",
		RunE: func(cmd *cobra.Command, args []string) error {
			defs, err := runtimemod.List(wsRoot)
			if err != nil {
				return err
			}
			if flagJSON {
				data, _ := json.MarshalIndent(defs, "", "  ")
				fmt.Println(string(data))
				return nil
			}
			fmt.Printf("Runtime Modules (%d):\n", len(defs))
			fmt.Printf("  %-18s  %-12s  %-10s  %-16s  %s\n", "ID", "NAME", "SOURCE", "PLATFORMS", "BINARY")
			for _, d := range defs {
				for _, w := range d.Warnings {
					fmt.Fprintf(os.Stderr, "[ws] warning: %s\n", w)
				}
				bin := d.ResolveBinary()
				if bin == "" {
					bin = "(not found)"
				}
				fmt.Printf("  %-18s  %-12s  %-10s  %-16s  %s\n",
					d.ID, d.Name, d.Source, strings.Join(d.Platforms, ","), bin)
			}
			if len(defs) == 0 {
				fmt.Println("  (no runtime modules discovered; author .ws/runtimes/<id>/runtime.toml)")
			}
			return nil
		},
	}
	listCmd.Flags().BoolVarP(&flagJSON, "json", "j", false, "Output as JSON")

	infoCmd := &cobra.Command{
		Use:   "info <id>",
		Short: "Print the full definition of a runtime module",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			defs, err := runtimemod.Discover(wsRoot)
			if err != nil {
				return err
			}
			d, ok := defs[args[0]]
			if !ok {
				return fmt.Errorf("runtime module %q not found (discovered: %s)",
					args[0], strings.Join(runtimemod.SortedIDs(defs), ", "))
			}
			for _, w := range d.Warnings {
				fmt.Fprintf(os.Stderr, "[ws] warning: %s\n", w)
			}
			fmt.Printf("id:           %s\n", d.ID)
			fmt.Printf("name:         %s\n", d.Name)
			fmt.Printf("description:  %s\n", d.Description)
			fmt.Printf("source:       %s\n", d.Source)
			fmt.Printf("platforms:    %s\n", strings.Join(d.Platforms, ", "))
			fmt.Printf("auto_priority: %d\n", d.AutoPriority)
			fmt.Printf("binaries:     %s\n", strings.Join(d.Binaries, ", "))
			if bin := d.ResolveBinary(); bin != "" {
				fmt.Printf("binary path:  %s\n", bin)
			} else {
				fmt.Printf("binary path:  (not found on PATH)\n")
			}
			if d.Version.Args != nil {
				fmt.Printf("version:      %s (regex %s", strings.Join(d.Version.Args, " "), d.Version.Regex)
				if d.Version.Minimum != "" {
					fmt.Printf(", minimum %s", d.Version.Minimum)
				}
				fmt.Printf(")\n")
			}
			fmt.Printf("connection:   mode=%s", d.Connection.Mode)
			if len(d.Connection.Env) > 0 {
				fmt.Printf(" env=[%s]", strings.Join(d.Connection.Env, ","))
			}
			if len(d.Connection.Preflight) > 0 {
				fmt.Printf(" preflight=[%s]", strings.Join(d.Connection.Preflight, " "))
			}
			fmt.Printf("\n")
			fmt.Printf("capabilities: %s\n", strings.Join(enabledCapabilities(d.Capabilities), ", "))
			if d.Capabilities.KeepIDFallback != "" {
				fmt.Printf("keep-id fallback: %s\n", d.Capabilities.KeepIDFallback)
			}
			fmt.Printf("args:         %d fragments\n", len(d.Args))
			fmt.Printf("ops:          %s\n", strings.Join(sortedOpKeys(d.Ops), ", "))
			return nil
		},
	}

	exportCmd := &cobra.Command{
		Use:     "export <id> [destination-dir]",
		Aliases: []string{"eject"},
		Short:   "Export a builtin runtime module for editing (default .ws/runtimes)",
		Args:    cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			dest := ".ws/runtimes"
			if len(args) > 1 {
				dest = args[1]
			}
			resolvedDest := config.ResolveFilePath(dest, wsRoot)
			files, err := exportRuntimeModule(id, resolvedDest)
			if err != nil {
				return err
			}
			fmt.Printf("[ws/runtime] Exported runtime module %q to %s\n", id, filepath.Join(resolvedDest, id))
			for _, f := range files {
				fmt.Printf("  -> %s\n", f)
			}
			fmt.Println("  Edits in this directory override the builtin for this workspace.")
			return nil
		},
	}

	rtCmd.AddCommand(listCmd, infoCmd, exportCmd)
	return rtCmd
}

// exportRuntimeModule copies the builtin runtime module <id> (all files in
// templates/runtimes/<id>/) to <destDir>/<id>/. Only builtin modules can be
// exported: user and workspace definitions are already editable in place.
func exportRuntimeModule(id, destDir string) ([]string, error) {
	if template.TemplateFS == nil {
		return nil, fmt.Errorf("template filesystem not initialized")
	}
	root := "templates/runtimes/" + id
	if _, err := fs.Stat(template.TemplateFS, root); err != nil {
		return nil, fmt.Errorf("builtin runtime module %q not found (see `ws runtime list`)", id)
	}
	var exported []string
	err := fs.WalkDir(template.TemplateFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		destPath := filepath.Join(destDir, id, rel)
		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return fmt.Errorf("creating directory %s: %w", filepath.Dir(destPath), err)
		}
		data, err := fs.ReadFile(template.TemplateFS, path)
		if err != nil {
			return fmt.Errorf("reading embedded template %s: %w", path, err)
		}
		if err := os.WriteFile(destPath, data, 0644); err != nil {
			return fmt.Errorf("writing file %s: %w", destPath, err)
		}
		exported = append(exported, destPath)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return exported, nil
}

// enabledCapabilities returns the true capability flags in sorted order.
func enabledCapabilities(c runtimemod.CapabilitySet) []string {
	var out []string
	for k, v := range c.Flags {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// sortedOpKeys returns the [ops] keys in sorted order.
func sortedOpKeys(ops map[string][]string) []string {
	out := make([]string, 0, len(ops))
	for k := range ops {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
