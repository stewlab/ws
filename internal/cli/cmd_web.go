package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"ws/internal/config"
	"ws/internal/web"
)

func newWebCommand(wsRoot string) *cobra.Command {
	var flagPort string
	var flagExposure string
	var flagToken string
	var flagBind string
	var flagNoAuth bool

	webCmd := &cobra.Command{
		Use:   "web",
		Short: "Start the ws Web UI Dashboard (authenticated via workspace access token, default :8484)",
		RunE: func(cmd *cobra.Command, args []string) error {
			port := flagPort
			if port == "" {
				port = "8484"
			}
			exp := flagExposure
			if exp == "" {
				exp = "localhost"
			}
			bind := flagBind
			if bind == "" {
				bind = os.Getenv("WS_BIND_ADDR")
			}
			sc := web.ServerConfig{
				WorkspaceRoot: wsRoot,
				ProfileName:   flagProfile,
				ConfigPath:    flagConfigPath,
				Port:          port,
				Exposure:      exp,
				BindAddr:      bind,
				Version:       buildVersion(),
				SpodVersion:   spodVersion,
				Token:         flagToken,
				NoAuth:        flagNoAuth,
			}
			return web.StartServer(sc)
		},
	}

	webCmd.Flags().StringVarP(&flagPort, "port", "P", "8484", "Port to listen on")
	webCmd.Flags().StringVar(&flagExposure, "exposure", "localhost", "Network exposure (localhost or lan)")
	webCmd.Flags().StringVar(&flagBind, "bind", "", "Explicit bind IP address (defaults to $WS_BIND_ADDR)")
	webCmd.Flags().StringVar(&flagToken, "token", "", "Custom authentication token (defaults to persistent workspace token in .ws/token)")
	webCmd.Flags().BoolVar(&flagNoAuth, "no-auth", false, "Disable token authentication (not recommended)")

	return webCmd
}

func newTokenCommand(wsRoot string) *cobra.Command {
	var flagRotate bool
	tokCmd := &cobra.Command{
		Use:   "token",
		Short: "Show or rotate the shared workspace access token (.ws/token) governing container modules",
		RunE: func(cmd *cobra.Command, args []string) error {
			if flagRotate {
				tok, err := config.RotateWorkspaceToken(wsRoot)
				if err != nil {
					return err
				}
				fmt.Printf("[ws] ✓ Rotated workspace access token in %s:\n%s\n", config.TokenFilePath(wsRoot), tok)
				return nil
			}
			tok, err := config.EnsureWorkspaceToken(wsRoot)
			if err != nil {
				return err
			}
			fmt.Println(tok)
			return nil
		},
	}
	tokCmd.Flags().BoolVarP(&flagRotate, "rotate", "r", false, "Generate and save a new random 256-bit workspace token")
	return tokCmd
}

func newProxyCommand(wsRoot string) *cobra.Command {
	var flagName string
	var flagPort string
	var flagExposure string
	var flagBindAddr string
	var flagTarget string
	var flagToken string
	var flagNoAuth bool

	proxyCmd := &cobra.Command{
		Use:    "proxy",
		Hidden: true,
		Short:  "Run a token-authenticated HTTP reverse proxy for a container module",
		RunE: func(cmd *cobra.Command, args []string) error {
			return web.StartProxyServer(web.ProxyConfig{
				WorkspaceRoot: wsRoot,
				Name:          flagName,
				Port:          flagPort,
				Exposure:      flagExposure,
				BindAddr:      flagBindAddr,
				TargetURL:     flagTarget,
				Command:       args,
				Token:         flagToken,
				NoAuth:        flagNoAuth,
			})
		},
	}
	proxyCmd.Flags().StringVar(&flagName, "name", "module", "Module name")
	proxyCmd.Flags().StringVarP(&flagPort, "port", "P", "", "Public port to listen on")
	proxyCmd.Flags().StringVar(&flagExposure, "exposure", "localhost", "Network exposure (localhost or lan)")
	proxyCmd.Flags().StringVar(&flagBindAddr, "bind", "", "Explicit bind IP address")
	proxyCmd.Flags().StringVar(&flagTarget, "target", "", "Upstream loopback URL (e.g. http://127.0.0.1:13084)")
	proxyCmd.Flags().StringVar(&flagToken, "token", "", "Workspace access token")
	proxyCmd.Flags().BoolVar(&flagNoAuth, "no-auth", false, "Disable token authentication")
	return proxyCmd
}
