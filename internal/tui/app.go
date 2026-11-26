package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"ws/internal/config"
	"ws/internal/logging"
	"ws/internal/runtime"
	"ws/internal/runtimemod"
)

// ViewType represents the active screen in the TUI.
type ViewType int

const (
	ViewDashboard ViewType = iota
	ViewDistros
	ViewTemplates
	ViewConfig
	ViewRuntime
	ViewLogs
)

// AppModel is the root Bubble Tea application model.
type AppModel struct {
	currentView ViewType
	wsRoot      string
	version     string
	spodVersion string
	cfg         *config.Config
	profile     *config.ResolvedProfile
	host        *runtime.HostInfo

	homeView      HomeModel
	distrosView   DistrosModel
	templatesView TemplatesModel
	configView    ConfigViewModel
	runtimeView   RuntimeModel
	logsView      LogsModel

	width  int
	height int

	// Action to trigger upon exit (e.g. run container)
	PendingAction string
}

// NewApp creates and initializes the root TUI model.
func NewApp(wsRoot, profileName, version, spodVersion string) (*AppModel, error) {
	cfg, err := config.Load("", wsRoot)
	if err != nil {
		cfg = config.DefaultConfig()
	}

	prof, err := cfg.Resolve(profileName)
	if err != nil {
		prof, _ = cfg.Resolve("default")
	}

	host, err := runtime.DetectHost(runtime.Preference(prof.Runtime, prof.RuntimeBin))
	if err != nil {
		return nil, fmt.Errorf("detecting host: %w", err)
	}

	return &AppModel{
		currentView:   ViewDashboard,
		wsRoot:        wsRoot,
		version:       version,
		spodVersion:   spodVersion,
		cfg:           cfg,
		profile:       prof,
		host:          host,
		homeView:      NewHomeModel(wsRoot, prof, host, version, spodVersion),
		distrosView:   NewDistrosModel(wsRoot),
		templatesView: NewTemplatesModel(wsRoot),
		configView:    NewConfigViewModel(cfg),
		runtimeView:   NewRuntimeModel(wsRoot, cfg, host),
		logsView:      NewLogsModel(wsRoot),
	}, nil
}

func (m *AppModel) Init() tea.Cmd {
	logging.Info(m.wsRoot, "tui", "dashboard opened (profile %s)", m.profile.Name)
	return tea.EnterAltScreen
}

func (m *AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case logsTickMsg:
		if m.currentView == ViewLogs {
			var cmd tea.Cmd
			m.logsView, cmd = m.logsView.Update(msg)
			return m, cmd
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.homeView = m.homeView.SetSize(msg.Width, msg.Height)
		m.distrosView = m.distrosView.SetSize(msg.Width, msg.Height)
		m.templatesView = m.templatesView.SetSize(msg.Width, msg.Height)
		m.configView = m.configView.SetSize(msg.Width, msg.Height)
		m.runtimeView = m.runtimeView.SetSize(msg.Width, msg.Height)
		m.logsView = m.logsView.SetSize(msg.Width, msg.Height)
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit

		case "esc", "q":
			if m.currentView != ViewDashboard {
				m.currentView = ViewDashboard
				// Reload configuration if changed by sub-views
				cfg, err := config.Load("", m.wsRoot)
				if err == nil {
					m.cfg = cfg
					m.profile, _ = cfg.Resolve("default")
					m.host, _ = runtime.DetectHost(runtime.Preference(m.profile.Runtime, m.profile.RuntimeBin))
					m.homeView = NewHomeModel(m.wsRoot, m.profile, m.host, m.version, m.spodVersion).SetSize(m.width, m.height)
					m.configView = NewConfigViewModel(cfg).SetSize(m.width, m.height)
				} else {
					m.homeView.refreshStatus()
				}
				return m, nil
			}
			return m, tea.Quit
		}

		// When in dashboard view
		if m.currentView == ViewDashboard {
			switch msg.String() {
			case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
				var cmd tea.Cmd
				m.homeView, cmd = m.homeView.Update(msg)
				return m, cmd
			case "m":
				m.currentView = ViewRuntime
				m.runtimeView = NewRuntimeModel(m.wsRoot, m.cfg, m.host).SetSize(m.width, m.height)
				return m, nil
			case "l":
				m.currentView = ViewLogs
				m.logsView = NewLogsModel(m.wsRoot).SetSize(m.width, m.height)
				return m, logsTick()
			case "o", "d":
				m.currentView = ViewDistros
				return m, nil
			case "t":
				m.currentView = ViewTemplates
				return m, nil
			case "e":
				m.currentView = ViewConfig
				return m, nil
			case "w":
				// Run interactive Huh wizard via executable subprocess
				cmd := exec.Command(os.Args[0], "init")
				return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
					return wizardDoneMsg{}
				})
			case "r":
				// Mark pending action to run container and exit TUI cleanly
				m.PendingAction = "run"
				return m, tea.Quit
			case "u":
				// Mark pending action to run container with package updates and exit TUI cleanly
				m.PendingAction = "run-update"
				return m, tea.Quit
			case "s":
				// Stop container
				if m.host != nil && m.profile != nil {
					_ = runtime.StopContainer(m.host.RuntimeBin, m.host.RuntimeName, m.profile.ContainerName)
					logging.Info(m.wsRoot, "tui", "stopped container %s", m.profile.ContainerName)
					m.homeView.refreshStatus()
					m.homeView.statusMessage = fmt.Sprintf("Stopped container %s", m.profile.ContainerName)
				}
				return m, nil
			case "c":
				// Mark pending action to recreate container
				m.PendingAction = "recreate"
				return m, tea.Quit
			case "b":
				// Back up container storage via the CLI implementation so
				// both surfaces share one code path; output streams here.
				cmd := exec.Command(os.Args[0], "storage", "backup")
				return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
					return storageBackupDoneMsg{err: err}
				})
			case "v":
				// Start / verify background container services via CLI subcommand
				cmd := exec.Command(os.Args[0], "service", "start")
				return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
					return serviceStartDoneMsg{err: err}
				})
			}
		}

		// Sub-view updates
		switch m.currentView {
		case ViewDistros:
			var cmd tea.Cmd
			m.distrosView, cmd = m.distrosView.Update(msg)
			return m, cmd
		case ViewTemplates:
			var cmd tea.Cmd
			m.templatesView, cmd = m.templatesView.Update(msg)
			return m, cmd
		case ViewConfig:
			var cmd tea.Cmd
			m.configView, cmd = m.configView.Update(msg)
			return m, cmd
		case ViewRuntime:
			var cmd tea.Cmd
			m.runtimeView, cmd = m.runtimeView.Update(msg)
			return m, cmd
		case ViewLogs:
			var cmd tea.Cmd
			m.logsView, cmd = m.logsView.Update(msg)
			return m, cmd
		}

	case storageBackupDoneMsg:
		if msg.err != nil {
			m.homeView.statusMessage = fmt.Sprintf("Storage backup failed: %v", msg.err)
		} else {
			m.homeView.statusMessage = "Storage backup complete — the archive path is printed above"
		}
		return m, nil

	case serviceStartDoneMsg:
		m.homeView.refreshStatus()
		if msg.err != nil {
			m.homeView.statusMessage = fmt.Sprintf("Service start failed: %v", msg.err)
		} else {
			m.homeView.statusMessage = "Container background services verified and running"
		}
		return m, nil

	case tea.MouseMsg:
		if m.currentView == ViewDashboard {
			var cmd tea.Cmd
			m.homeView, cmd = m.homeView.Update(msg)
			return m, cmd
		}
		if m.currentView == ViewLogs {
			var cmd tea.Cmd
			m.logsView, cmd = m.logsView.Update(msg)
			return m, cmd
		}

	case wizardDoneMsg:
		// Reload configuration after wizard finishes
		cfg, err := config.Load("", m.wsRoot)
		if err == nil {
			m.cfg = cfg
			m.profile, _ = cfg.Resolve("default")
			m.host, _ = runtime.DetectHost(runtime.Preference(m.profile.Runtime, m.profile.RuntimeBin))
			m.homeView = NewHomeModel(m.wsRoot, m.profile, m.host, m.version, m.spodVersion).SetSize(m.width, m.height)
			m.configView = NewConfigViewModel(cfg).SetSize(m.width, m.height)
		}
		return m, nil
	}

	return m, nil
}

func (m *AppModel) cycleRuntime() {
	runtimes := append([]string{"auto", "spod"}, runtimemod.KnownIDs()...)
	current := m.cfg.Defaults.Runtime
	if current == "" {
		current = "auto"
	}
	next := runtimes[0]
	for i, r := range runtimes {
		if r == current {
			next = runtimes[(i+1)%len(runtimes)]
			break
		}
	}
	m.cfg.Defaults.Runtime = next
	m.cfg.Defaults.RuntimeBin = ""

	// Persist to configuration
	savePath := filepath.Join(m.wsRoot, ".ws", "config.toml")
	if m.cfg.LoadedPath != "" {
		savePath = m.cfg.LoadedPath
	}
	_ = m.cfg.Save(savePath)

	// Re-resolve profile and re-detect host
	m.profile, _ = m.cfg.Resolve("default")
	var err error
	m.host, err = runtime.DetectHost(runtime.Preference(m.profile.Runtime, m.profile.RuntimeBin))
	m.homeView = NewHomeModel(m.wsRoot, m.profile, m.host, m.version, m.spodVersion)
	m.configView = NewConfigViewModel(m.cfg)
	if err != nil {
		m.homeView.statusMessage = fmt.Sprintf("Runtime '%s' unavailable: %v", next, err)
		return
	}
	m.homeView.statusMessage = fmt.Sprintf("Switched runtime to '%s' (active engine: %s)", next, m.host.RuntimeName)
}

func (m *AppModel) renderTargetBanner() string {
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	bold := lipgloss.NewStyle().Bold(true)
	goodStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true)
	badStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)

	cName := config.DefaultContainerName(m.wsRoot)
	if m.profile != nil && m.profile.ContainerName != "" {
		cName = m.profile.ContainerName
	}
	status := badStyle.Render("● STOPPED")
	if m.homeView.containerStatus.Running {
		status = goodStyle.Render("● RUNNING")
	}

	pName := "default"
	if m.profile != nil && m.profile.Name != "" {
		pName = m.profile.Name
	}

	bannerBox := lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(0, 1).
		MarginBottom(1)

	line := fmt.Sprintf(" %s %s [%s]  │  %s %s  │  %s %s",
		keyStyle.Render("Focused Target:"), bold.Render(cName), status,
		dim.Render("Workspace:"), bold.Render(m.wsRoot),
		dim.Render("Profile:"), bold.Render(pName),
	)
	return bannerBox.Render(line) + "\n"
}

func (m *AppModel) View() string {
	switch m.currentView {
	case ViewDistros:
		return m.renderTargetBanner() + m.distrosView.View()
	case ViewTemplates:
		return m.renderTargetBanner() + m.templatesView.View()
	case ViewConfig:
		return m.renderTargetBanner() + m.configView.View()
	case ViewRuntime:
		return m.renderTargetBanner() + m.runtimeView.View()
	case ViewLogs:
		return m.renderTargetBanner() + m.logsView.View()
	default:
		return m.homeView.View()
	}
}

type wizardDoneMsg struct{}

type storageBackupDoneMsg struct{ err error }

type serviceStartDoneMsg struct{ err error }

// LaunchTUI runs the interactive terminal UI.
func LaunchTUI(wsRoot, profileName, version, spodVersion string) (string, error) {
	app, err := NewApp(wsRoot, profileName, version, spodVersion)
	if err != nil {
		return "", err
	}

	p := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		return "", fmt.Errorf("running TUI: %w", err)
	}

	if app.PendingAction == "run" || app.PendingAction == "recreate" {
		isFirstCreate := !app.homeView.containerStatus.Exists || app.PendingAction == "recreate"
		if isFirstCreate {
			shouldUpdate := app.profile != nil && app.profile.UpdateOnCreate
			if app.cfg.Defaults.UpdateOnCreate == nil {
				_ = huh.NewForm(huh.NewGroup(
					huh.NewConfirm().
						Title("Update container OS & software packages on first create?").
						Description("Runs distribution package manager upgrade inside the container").
						Value(&shouldUpdate),
				)).Run()
			}
			if shouldUpdate {
				app.PendingAction += "-update"
			}
		}
	}

	return app.PendingAction, nil
}
