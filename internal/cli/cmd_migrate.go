package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/runtimemod"
)

// newMigrateCommand builds `ws config migrate`: a consent-gated rewrite of
// pre-module configs to their canonical form. Dry-run (diff) is the
// default; --write applies with a .bak copy, matching the repo's consent
// rules (non-interactive safety, default No).
func newMigrateCommand(wsRoot string) *cobra.Command {
	var write bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Rewrite deprecated config keys to their canonical form (diff by default, --write to apply)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			original, err := os.ReadFile(savePath)
			if os.IsNotExist(err) {
				fmt.Println("[ws] No config file found; nothing to migrate.")
				return nil
			}
			if err != nil {
				return fmt.Errorf("reading %s: %w", savePath, err)
			}

			// Rewrite legacy runtime values to the canonical spelling.
			rewriteRuntime := func(p *config.ProfileConfig) {
				rt := p.Runtime
				if rt == "" || rt == "auto" {
					return
				}
				if strings.Contains(rt, ":") {
					// Legacy <id>:<path> -> runtime = <id>, runtime_bin = <path>
					parts := strings.SplitN(rt, ":", 2)
					if _, known := runtimemod.Lookup(parts[0]); known {
						p.Runtime = parts[0]
						p.RuntimeBin = parts[1]
						return
					}
				}
				if strings.ContainsAny(rt, `/\`) {
					return // a binary path is already canonical for runtime
				}
				if rt == "custom" {
					// Resolve what "custom" actually selects today.
					if _, name, _, rErr := runtime.Resolve(wsRoot, ""); rErr == nil && name != "" {
						p.Runtime = name
					}
				}
			}
			rewriteRuntime(&cfg.Defaults)
			for name, p := range cfg.Profiles {
				rewriteRuntime(&p)
				cfg.Profiles[name] = p
			}

			// The canonical bytes come from cfg.Save (the same atomic,
			// sanitized writer every ws save uses) staged next to the
			// original; a direct toml.Marshal would skip that
			// normalization and disagree with ws's own saves.
			staging := savePath + ".migrated"
			cfg.Save(staging)
			canonical, rErr := os.ReadFile(staging)
			_ = os.Remove(staging)
			if rErr != nil {
				return fmt.Errorf("staging canonical config: %w", rErr)
			}
			if bytes.Equal(normalize(original), normalize(canonical)) {
				fmt.Println("[ws] Nothing to migrate: config is already canonical.")
				config.ClearDeprecationStore(wsRoot)
				return nil
			}

			fmt.Print(unifiedSimplified(savePath, original, canonical))
			if !write {
				fmt.Println("\n[ws] Dry run: nothing written. Re-run with --write to apply (a .bak copy is kept).")
				return nil
			}
			bak := savePath + ".bak"
			if err := os.WriteFile(bak, original, 0644); err != nil {
				return fmt.Errorf("writing backup %s: %w", bak, err)
			}
			if err := os.WriteFile(savePath, canonical, 0644); err != nil {
				return fmt.Errorf("writing %s: %w", savePath, err)
			}
			config.ClearDeprecationStore(wsRoot)
			fmt.Printf("[ws] ✓ Migrated %s (backup: %s). Re-run `ws config migrate` to confirm it is a no-op.\n", savePath, bak)
			return nil
		},
	}
	cmd.Flags().BoolVar(&write, "write", false, "Apply the migration (default is a dry-run diff)")
	return cmd
}

// normalize trims whitespace and comments so a semantically identical file
// does not read as a change.
func normalize(b []byte) []byte {
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	data, _ := json.Marshal(out)
	return data
}

// unifiedSimplified renders a compact line-level diff for the dry run.
func unifiedSimplified(path string, oldB, newB []byte) string {
	oldLines := strings.Split(string(oldB), "\n")
	newLines := strings.Split(string(newB), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s (current)\n+++ %s (canonical)\n", path, path)
	for _, l := range removedLines(oldLines, newLines) {
		fmt.Fprintf(&b, "-%s\n", l)
	}
	for _, l := range removedLines(newLines, oldLines) {
		fmt.Fprintf(&b, "+%s\n", l)
	}
	return b.String()
}

// removedLines lists lines of `from` absent from `other` (whitespace-
// normalized multiset difference).
func removedLines(from, other []string) []string {
	otherSet := map[string]int{}
	for _, l := range other {
		otherSet[strings.TrimSpace(l)]++
	}
	var out []string
	for _, l := range from {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if otherSet[t] > 0 {
			otherSet[t]--
			continue
		}
		out = append(out, l)
	}
	return out
}
