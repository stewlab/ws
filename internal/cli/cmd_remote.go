package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/module"
)

func newRemoteCommand(wsRoot string) *cobra.Command {
	remCmd := &cobra.Command{
		Use:     "remote",
		Aliases: []string{"remotes"},
		Short:   "Manage consume-only remote ws appliance connections across the LAN",
	}

	var flagJSON bool
	listCmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List configured remote ws appliance endpoints",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			if flagJSON {
				data, _ := json.MarshalIndent(cfg.Remotes, "", "  ")
				fmt.Println(string(data))
				return nil
			}

			if len(cfg.Remotes) == 0 {
				fmt.Println("[ws] No remote endpoints configured (add with 'ws remote add <name> <url>').")
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))
			dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#767676"))

			fmt.Println(headerStyle.Render("Configured Remotes (Consume-Only):"))
			fmt.Printf("  %-16s  %-24s  %s\n", "NAME", "URL", "ENDPOINTS")
			var names []string
			for k := range cfg.Remotes {
				names = append(names, k)
			}
			sort.Strings(names)

			for _, name := range names {
				rem := cfg.Remotes[name]
				endpoints := remoteEndpoints(rem)
				epStr := dimStyle.Render("(none)")
				if len(endpoints) > 0 {
					epStr = strings.Join(endpoints, ", ")
				}
				fmt.Printf("  %-16s  %-24s  %s\n", keyStyle.Render(name), rem.URL, epStr)
			}
			return nil
		},
	}
	listCmd.Flags().BoolVarP(&flagJSON, "json", "j", false, "Output as JSON")

	var flagPorts []string

	addCmd := &cobra.Command{
		Use:   "add <name> <url>",
		Short: "Add a consume-only remote ws appliance endpoint",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			rawURL := args[1]
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			if cfg.Remotes == nil {
				cfg.Remotes = make(map[string]config.RemoteConfig)
			}

			services := map[string]string{}
			for _, spec := range flagPorts {
				parts := strings.SplitN(spec, "=", 2)
				if len(parts) != 2 || parts[0] == "" {
					return fmt.Errorf("invalid --port %q: expected <module>=<port>", spec)
				}
				services[parts[0]] = parts[1]
			}
			// Discovered modules with a [remote] default port join the
			// endpoint list automatically unless explicitly overridden.
			if moduleDefs, err := module.Discover(wsRoot); err == nil {
				for id, def := range moduleDefs {
					if def.Remote == nil {
						continue
					}
					if _, explicit := services[id]; !explicit {
						services[id] = ""
					}
				}
			}
			cfg.Remotes[name] = config.RemoteConfig{
				URL:      rawURL,
				Services: services,
			}

			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}
			fmt.Printf("[ws] ✓ Added remote %q (%s) to %s\n", name, rawURL, savePath)
			return nil
		},
	}
	addCmd.Flags().StringArrayVar(&flagPorts, "port", nil, "Service port override, <module>=<port> (repeatable; discovered modules join with their default port)")

	rmCmd := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Remove a remote ws appliance endpoint",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				return err
			}
			if cfg.Remotes == nil || cfg.Remotes[name].URL == "" {
				return fmt.Errorf("remote %q not found", name)
			}
			delete(cfg.Remotes, name)
			savePath := cfg.LoadedPath
			if savePath == "" {
				savePath = filepath.Join(wsRoot, ".ws", "config.toml")
			}
			if err := cfg.Save(savePath); err != nil {
				return err
			}
			fmt.Printf("[ws] ✓ Removed remote %q from %s\n", name, savePath)
			return nil
		},
	}

	var statusJSON bool
	statusCmd := &cobra.Command{
		Use:     "status [name...]",
		Aliases: []string{"check", "ping"},
		Short:   "Probe configured remote ws appliances and report cluster endpoint health",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(flagConfigPath, wsRoot)
			if err != nil {
				cfg = config.DefaultConfig()
			}
			if len(cfg.Remotes) == 0 {
				fmt.Println("[ws] No remote endpoints configured (add with 'ws remote add <name> <url>').")
				return nil
			}

			type remoteEndpointStatus struct {
				Service   string `json:"service"`
				Port      string `json:"port"`
				Online    bool   `json:"online"`
				LatencyMs int64  `json:"latency_ms"`
			}
			type remoteNodeStatus struct {
				Name      string                 `json:"name"`
				Host      string                 `json:"host"`
				Online    bool                   `json:"online"`
				Endpoints []remoteEndpointStatus `json:"endpoints"`
			}

			var names []string
			if len(args) > 0 {
				for _, a := range args {
					if _, ok := cfg.Remotes[a]; !ok {
						return fmt.Errorf("remote %q not found", a)
					}
					names = append(names, a)
				}
			} else {
				for k := range cfg.Remotes {
					names = append(names, k)
				}
				sort.Strings(names)
			}

			var results []remoteNodeStatus
			for _, name := range names {
				rem := cfg.Remotes[name]
				host := rem.URL
				if u, uErr := url.Parse(rem.URL); uErr == nil && u.Hostname() != "" {
					host = u.Hostname()
				}
				type svcPort = struct{ svc, port string }
				var pairs []svcPort
				for svc, port := range rem.Services {
					pairs = append(pairs, svcPort{svc, port})
				}
				sort.Slice(pairs, func(i, j int) bool { return pairs[i].svc < pairs[j].svc })
				node := remoteNodeStatus{Name: name, Host: host}
				for _, p := range pairs {
					if p.port == "" {
						continue
					}
					t0 := time.Now()
					conn, dErr := net.DialTimeout("tcp", net.JoinHostPort(host, p.port), 800*time.Millisecond)
					lat := time.Since(t0).Milliseconds()
					up := dErr == nil
					if conn != nil {
						_ = conn.Close()
					}
					if up {
						node.Online = true
					}
					node.Endpoints = append(node.Endpoints, remoteEndpointStatus{
						Service:   p.svc,
						Port:      p.port,
						Online:    up,
						LatencyMs: lat,
					})
				}
				results = append(results, node)
			}

			if statusJSON {
				data, _ := json.MarshalIndent(results, "", "  ")
				fmt.Println(string(data))
				return nil
			}

			headerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00D7D7"))
			goodStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#04B575"))
			badStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF5F87"))

			fmt.Println(headerStyle.Render("Remote Cluster Status:"))
			fmt.Printf("  %-12s  %-14s  %-18s  %s\n", "STATUS", "REMOTE", "HOST", "SERVICES")
			for _, n := range results {
				badge := badStyle.Render("○ offline")
				if n.Online {
					badge = goodStyle.Render("● online")
				}
				var parts []string
				for _, ep := range n.Endpoints {
					if ep.Online {
						parts = append(parts, fmt.Sprintf("%s:%s(✓ %dms)", ep.Service, ep.Port, ep.LatencyMs))
					} else {
						parts = append(parts, fmt.Sprintf("%s:%s(✗)", ep.Service, ep.Port))
					}
				}
				pad := 14 - lipgloss.Width(badge)
				if pad < 2 {
					pad = 2
				}
				fmt.Printf("  %s%s%-14s  %-18s  %s\n", badge, strings.Repeat(" ", pad), n.Name, n.Host, strings.Join(parts, "  "))
			}
			return nil
		},
	}
	statusCmd.Flags().BoolVarP(&statusJSON, "json", "j", false, "Output as JSON")

	remCmd.AddCommand(listCmd, addCmd, rmCmd, statusCmd)
	return remCmd
}

// remoteEndpoints renders a remote's service endpoint labels for display.
func remoteEndpoints(rem config.RemoteConfig) []string {
	var endpoints []string
	for svc, port := range rem.Services {
		endpoints = append(endpoints, svc+":"+port)
	}
	sort.Strings(endpoints)
	return endpoints
}
