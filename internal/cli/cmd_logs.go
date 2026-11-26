package cli

import (
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"ws/internal/logging"
	"ws/internal/runtime"
)

// followAppLog prints the shared application log and then polls for new
// entries until interrupted.
func followAppLog(wsRoot string, tail int, level, source, query string) error {
	seen := 0
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	first := true
	for {
		entries, err := logging.ReadEntries(wsRoot, 0, level, source, query)
		if err != nil {
			return err
		}
		start := seen
		if first {
			start = 0
			if tail > 0 && len(entries) > tail {
				start = len(entries) - tail
			}
			first = false
		}
		if start > len(entries) { // log rotated underneath us
			start = 0
		}
		for _, e := range entries[start:] {
			fmt.Println(logging.FormatEntry(e))
		}
		seen = len(entries)
		select {
		case <-sig:
			return nil
		case <-time.After(700 * time.Millisecond):
		}
	}
}

// newLogsCommand builds `ws logs`.
func newLogsCommand(wsRoot string) *cobra.Command {
	var logsTail int
	var logsFollow bool
	var logsLastError bool
	var logsService string
	var logsApp bool
	var logsLevel, logsSource, logsGrep string
	logsCmd := &cobra.Command{
		Use:   "logs [profile]",
		Short: "Show logs: container (default), --app for the ws CLI/TUI/web log, -s <service>, --last-error",
		Long: `Show logs.

  ws logs                 container logs
  ws logs -s forgejo      background service logs
  ws logs --app           ws's own log (.ws/logs/ws.log) shared by the CLI, TUI and web UI
  ws logs --app -f        follow it; filter with --level, --source (cli|tui|web) and --grep
  ws logs --last-error    full diagnostics of the most recent error or crash`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if logsLastError {
				content, err := logging.GetLastError(wsRoot)
				if err != nil {
					return err
				}
				fmt.Print(content)
				return nil
			}
			if logsApp {
				if logsFollow {
					return followAppLog(wsRoot, logsTail, logsLevel, logsSource, logsGrep)
				}
				entries, err := logging.ReadEntries(wsRoot, logsTail, logsLevel, logsSource, logsGrep)
				if err != nil {
					return err
				}
				if len(entries) == 0 {
					fmt.Printf("no log entries yet in %s\n", logging.AppLogPath(wsRoot))
				}
				for _, e := range entries {
					fmt.Println(logging.FormatEntry(e))
				}
				return nil
			}
			profName := flagProfile
			if len(args) > 0 {
				profName = args[0]
			}
			if logsService != "" {
				return streamServiceLog(wsRoot, profName, logsService, logsTail, logsFollow)
			}
			prof, host, err := resolveContext(wsRoot, args)
			if err != nil {
				return err
			}
			st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
			if err != nil {
				return err
			}
			if !st.Exists {
				return fmt.Errorf("container %s does not exist — nothing to log (create it with 'ws run' first)", prof.ContainerName)
			}
			return runtime.ContainerLogs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, logsTail, logsFollow)
		},
	}
	logsCmd.Flags().IntVar(&logsTail, "tail", 100, "Number of lines to show from the end")
	logsCmd.Flags().BoolVarP(&logsFollow, "follow", "f", false, "Follow log output")
	logsCmd.Flags().StringVarP(&logsService, "service", "s", "", "View or follow logs for a background service")
	logsCmd.Flags().BoolVar(&logsLastError, "last-error", false, "Show the most recent error or crash diagnostic log")
	logsCmd.Flags().BoolVar(&logsApp, "app", false, "Show ws's own application log (CLI, TUI and web) instead of container logs")
	logsCmd.Flags().StringVar(&logsLevel, "level", "", "With --app: minimum level (debug, info, warn, error)")
	logsCmd.Flags().StringVar(&logsSource, "source", "", "With --app: only entries from cli, tui or web")
	logsCmd.Flags().StringVar(&logsGrep, "grep", "", "With --app: only entries containing this text")
	return logsCmd
}
