package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"

	"ws/internal/config"
)

// configHeader returns the file's leading comment block (everything before
// the first key or table header) — toml.Marshal cannot round-trip comments,
// and `ws config set` must keep the workspace doc comment it did not touch.
func configHeader(original []byte) string {
	header := ""
	for _, line := range strings.Split(string(original), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" && header == "" {
			continue // skip leading blank lines
		}
		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			header += line + "\n"
			continue
		}
		break // first non-comment line: the doc block ends here
	}
	return header
}

// newConfigCommand builds `ws config` and its path/edit/show/get/set subcommands.
func newConfigCommand(wsRoot string) *cobra.Command {
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect, get, set, or edit TOML configuration",
	}
	configPathCmd := &cobra.Command{
		Use:   "path",
		Short: "Display the active configuration file path",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			if cfg.LoadedPath != "" {
				fmt.Println(cfg.LoadedPath)
			} else {
				fmt.Println("No configuration file found on disk (using built-in defaults)")
			}
			return nil
		},
	}
	configCmd.AddCommand(configPathCmd)

	configEditCmd := &cobra.Command{
		Use:   "edit",
		Short: "Open active config file in $EDITOR",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			target := cfg.LoadedPath
			if target == "" {
				target = filepath.Join(wsRoot, ".ws", "config.toml")
				if err := cfg.Save(target); err != nil {
					return err
				}
			}
			editor := os.Getenv("EDITOR")
			if editor == "" {
				editor = "nano"
			}
			c := exec.Command(editor, target)
			c.Stdin = os.Stdin
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
	configCmd.AddCommand(configEditCmd)

	configShowCmd := &cobra.Command{
		Use:   "show",
		Short: "Dump active configuration TOML to stdout",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			if cfg.LoadedPath == "" {
				fmt.Println("# No configuration file found — showing built-in defaults.")
			}
			data, err := toml.Marshal(cfg)
			if err != nil {
				return err
			}
			fmt.Print(string(data))
			return nil
		},
	}
	configCmd.AddCommand(configShowCmd)

	configGetCmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Get the value of a configuration key (e.g. defaults.container_name)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			targetPath := cfg.LoadedPath
			if targetPath == "" {
				targetPath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			var raw map[string]any
			if data, rErr := os.ReadFile(targetPath); rErr == nil {
				_ = toml.Unmarshal(data, &raw)
			}
			if raw == nil {
				data, _ := toml.Marshal(cfg)
				_ = toml.Unmarshal(data, &raw)
			}
			parts := strings.Split(args[0], ".")
			var current any = raw
			for _, part := range parts {
				m, ok := current.(map[string]any)
				if !ok {
					return fmt.Errorf("key %q not found", args[0])
				}
				val, exists := m[part]
				if !exists {
					return fmt.Errorf("key %q not found", args[0])
				}
				current = val
			}
			switch v := current.(type) {
			case string:
				fmt.Println(v)
			default:
				bytes, err := json.Marshal(v)
				if err != nil {
					fmt.Printf("%v\n", v)
				} else {
					fmt.Println(string(bytes))
				}
			}
			return nil
		},
	}
	configCmd.AddCommand(configGetCmd)

	configSetCmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set the value of a configuration key (e.g. security.default_exposure localhost)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			targetPath := cfg.LoadedPath
			if targetPath == "" {
				targetPath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			var raw map[string]any
			var original []byte
			if orig, rErr := os.ReadFile(targetPath); rErr == nil {
				original = orig
				_ = toml.Unmarshal(orig, &raw)
			}
			if raw == nil {
				raw = make(map[string]any)
			}
			parts := strings.Split(args[0], ".")
			valStr := args[1]
			var val any = valStr
			if valStr == "true" {
				val = true
			} else if valStr == "false" {
				val = false
			} else if intVal, err := strconv.Atoi(valStr); err == nil {
				val = intVal
			}

			current := raw
			for i := 0; i < len(parts)-1; i++ {
				sub, ok := current[parts[i]].(map[string]any)
				if !ok {
					sub = make(map[string]any)
					current[parts[i]] = sub
				}
				current = sub
			}
			current[parts[len(parts)-1]] = val

			data, err := toml.Marshal(raw)
			if err != nil {
				return err
			}
			// toml.Marshal cannot round-trip comments: re-attach the file's
			// original header block so `ws config set` keeps the workspace
			// doc comment it did not touch (campaign L-3).
			if header := configHeader(original); header != "" {
				data = append([]byte(header), data...)
			}
			if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
				return err
			}
			// Write through a temp file + rename so a crash never truncates
			// the config (campaign L-4; mirrors config.Save).
			tmp := targetPath + ".tmp"
			if err := os.WriteFile(tmp, data, 0644); err != nil {
				return err
			}
			if err := os.Rename(tmp, targetPath); err != nil {
				return err
			}
			fmt.Printf("[ws] ✓ Set %s = %v in %s\n", args[0], val, targetPath)
			return nil
		},
	}
	configCmd.AddCommand(configSetCmd)
	configCmd.AddCommand(newMigrateCommand(wsRoot))

	return configCmd
}
