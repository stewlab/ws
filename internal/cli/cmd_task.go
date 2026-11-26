package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"syscall"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/module"
)

// newTaskCommand builds `ws task [name] [args...]`.
func newTaskCommand(wsRoot string) *cobra.Command {
	taskCmd := &cobra.Command{
		Use:                "task [name] [args...]",
		Aliases:            []string{"tasks", "run-task"},
		Short:              "List or execute workspace tasks defined in .ws/config.toml or .ws/ws.lua",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return cmd.Help()
			}
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			// Enabled service modules contribute tasks to the same map —
			// without the expansion, `ws task <module-task>` cannot find
			// them (same merge the service engine runs).
			_ = module.ApplyToConfig(wsRoot, cfg)

			// Ctrl+C cancels in-flight subprocesses started by the task
			// instead of orphaning them (campaign M-6).
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			eng := newLuaEngine(wsRoot)
			eng.Ctx = ctx
			defer eng.Close()
			if err := eng.LoadExtensions(); err != nil {
				return err
			}

			// Merge task descriptions (TOML + Lua)
			descriptions := make(map[string]string)
			for name, tc := range cfg.Tasks {
				descriptions[name] = tc.Description
			}
			for name, spec := range eng.Tasks {
				descriptions[name] = spec.Description
			}

			if len(args) == 0 || (len(args) == 1 && (args[0] == "list" || args[0] == "ls")) {
				if len(descriptions) == 0 {
					fmt.Println("[ws] No tasks registered (define [tasks.<name>] in .ws/config.toml or ws.task in .ws/ws.lua).")
					return nil
				}
				var names []string
				for k := range descriptions {
					names = append(names, k)
				}
				sort.Strings(names)
				fmt.Printf("%-22s  %s\n", "TASK", "DESCRIPTION")
				for _, name := range names {
					fmt.Printf("%-22s  %s\n", name, descriptions[name])
				}
				return nil
			}

			taskName := args[0]
			taskArgs := args[1:]

			// If Lua task exists, run it; otherwise run TOML task
			if _, ok := eng.Tasks[taskName]; ok {
				return eng.RunTask(taskName, taskArgs)
			}
			if _, ok := eng.Commands[taskName]; ok {
				return eng.RunTask(taskName, taskArgs)
			}
			if tc, ok := cfg.Tasks[taskName]; ok {
				return runTOMLTask(wsRoot, taskName, tc, taskArgs)
			}
			return fmt.Errorf("task %q not found in .ws/config.toml or .ws/ws.lua", taskName)
		},
	}
	return taskCmd
}

func runTOMLTask(wsRoot, name string, tc config.TaskConfig, args []string) error {
	cmdSlice := config.CommandSlice(tc.Command)
	if len(cmdSlice) == 0 {
		return fmt.Errorf("task %q has an empty command", name)
	}
	// If command is `sh -c <script>`, pass positional args via `sh -c <script> sh args...`
	if len(cmdSlice) == 3 && cmdSlice[0] == "sh" && cmdSlice[1] == "-c" && len(args) > 0 {
		cmdSlice = append(cmdSlice, "sh")
		cmdSlice = append(cmdSlice, args...)
	} else {
		cmdSlice = append(cmdSlice, args...)
	}

	if tc.Target == "container" {
		_, _, _, err := execInWorkspaceContainer(wsRoot, flagProfile, cmdSlice, tc.Env, tc.WorkDir, false)
		return err
	}

	c := exec.Command(cmdSlice[0], cmdSlice[1:]...)
	if tc.WorkDir != "" {
		c.Dir = config.ResolveFilePath(tc.WorkDir, wsRoot)
	} else {
		c.Dir = wsRoot
	}
	c.Env = os.Environ()
	for k, v := range tc.Env {
		c.Env = append(c.Env, fmt.Sprintf("%s=%s", k, v))
	}
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

// attachLuaUserCommands loads ~/.config/ws/init.lua and .ws/ws.lua and attaches any ws.command(...)
// entries as top-level Cobra commands if they don't collide with built-in commands.
func attachLuaUserCommands(rootCmd *cobra.Command, wsRoot string) {
	eng := newLuaEngine(wsRoot)
	defer eng.Close()
	if err := eng.LoadExtensions(); err != nil {
		return
	}
	existing := make(map[string]bool)
	for _, c := range rootCmd.Commands() {
		existing[c.Name()] = true
		for _, a := range c.Aliases {
			existing[a] = true
		}
	}
	for name, spec := range eng.Commands {
		if existing[name] {
			continue
		}
		cmdName := name
		shortDesc := spec.Short
		if shortDesc == "" {
			shortDesc = spec.Description
		}
		longDesc := spec.Long
		if longDesc == "" {
			longDesc = shortDesc
		}
		customCmd := &cobra.Command{
			Use:                fmt.Sprintf("%s [args...]", cmdName),
			Short:              shortDesc,
			Long:               longDesc,
			DisableFlagParsing: true,
			RunE: func(c *cobra.Command, args []string) error {
				if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
					return c.Help()
				}
				runEng := newLuaEngine(wsRoot)
				defer runEng.Close()
				if err := runEng.LoadExtensions(); err != nil {
					return err
				}
				return runEng.RunTask(cmdName, args)
			},
		}
		rootCmd.AddCommand(customCmd)
	}
}
