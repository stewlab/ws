package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"ws/internal/config"
	"ws/internal/qemu"
	"ws/internal/runtime"
	"ws/internal/services"
)

// HomeModel displays the main dashboard with container status, network, storage, services, and quick actions.
type HomeModel struct {
	workspaceRoot   string
	profile         *config.ResolvedProfile
	host            *runtime.HostInfo
	containerStatus runtime.ContainerStatus
	imageTag        string
	imagePresent    bool
	storagePath     string
	width           int
	height          int
	statusMessage   string
	version         string
	spodVersion     string
	configLoaded    bool
	services        []services.ResolvedService
	viewport        viewport.Model
	ready           bool
}

// NewHomeModel initializes the dashboard model.
func NewHomeModel(wsRoot string, prof *config.ResolvedProfile, host *runtime.HostInfo, version, spodVersion string) HomeModel {
	vp := viewport.New(80, 24)
	vp.MouseWheelEnabled = true
	m := HomeModel{
		workspaceRoot: wsRoot,
		version:       version,
		spodVersion:   spodVersion,
		profile:       prof,
		host:          host,
		configLoaded:  config.FindConfigFile(wsRoot) != "",
		viewport:      vp,
	}
	m.refreshStatus()
	return m
}

func (m *HomeModel) refreshStatus() {
	if m.host != nil && m.profile != nil {
		st, _ := runtime.InspectContainer(m.host.RuntimeBin, m.host.RuntimeName, m.profile.ContainerName)
		m.containerStatus = st

		imgTag := m.profile.ImageName
		m.imageTag = imgTag
		if imgTag != "" {
			m.imagePresent = runtime.ImageExists(m.host.RuntimeBin, m.host.RuntimeName, imgTag)
		}

		if m.profile.HomeMode == "isolated" {
			m.storagePath = runtime.HomeVolumePath(m.host, m.profile)
		} else if m.profile.HomeMode == "host" {
			m.storagePath = m.host.HomeDir
		}
	}

	pName := "default"
	if m.profile != nil && m.profile.Name != "" {
		pName = m.profile.Name
	}
	svcs, err := services.ResolveWorkspaceServices(m.workspaceRoot, pName, "")
	if err == nil {
		if m.containerStatus.Running && m.host != nil && m.profile != nil {
			for i := range svcs {
				svcs[i].Running = services.IsServiceRunning(m.host, m.profile.ContainerName, svcs[i])
			}
		}
		m.services = svcs
	}
}

func (m HomeModel) Init() tea.Cmd {
	return nil
}

func (m HomeModel) Update(msg tea.Msg) (HomeModel, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m = m.SetSize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyMsg, tea.MouseMsg:
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m HomeModel) renderBody() string {
	bold := lipgloss.NewStyle().Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	section := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	valStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF"))
	goodStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true)
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	badStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Bold(true)

	var s string

	// ── Prominent Focused Target Hero Box ──
	cName := config.DefaultContainerName(m.workspaceRoot)
	if m.profile != nil && m.profile.ContainerName != "" {
		cName = m.profile.ContainerName
	}
	statusStr := badStyle.Render("● STOPPED / NOT CREATED")
	statusBorderColor := lipgloss.Color("#FF5F87")
	if m.containerStatus.Running {
		statusStr = goodStyle.Render("● RUNNING")
		statusBorderColor = lipgloss.Color("#04B575")
	} else if m.containerStatus.Exists {
		statusStr = warnStyle.Render("○ CREATED (STOPPED)")
		statusBorderColor = lipgloss.Color("#FFAF00")
	}

	pName := "default"
	osName := config.DefaultConfig().Defaults.OS
	archName := qemu.HostArch()
	homeMode := "isolated"
	if m.profile != nil {
		pName = m.profile.Name
		if m.profile.OS != "" {
			osName = m.profile.OS
		}
		if m.profile.Arch != "" {
			archName = m.profile.Arch
		}
		if m.profile.HomeMode != "" {
			homeMode = m.profile.HomeMode
		}
	}

	rtEngine := "spod (embedded)"
	if m.host != nil && m.host.RuntimeName != "" {
		rtEngine = m.host.RuntimeName
	}

	heroWidth := 74
	if m.width > 12 {
		heroWidth = m.width - 6
		if heroWidth > 88 {
			heroWidth = 88
		}
	}

	heroBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(statusBorderColor).
		Padding(0, 1).
		Width(heroWidth)

	heroContent := fmt.Sprintf(
		"  %s  %s  %s\n  %s %s (%s)\n  %s  %s (%s)  │  %s %s  │  %s %s",
		keyStyle.Render("FOCUSED CONTAINER:"), bold.Render(cName), statusStr,
		keyStyle.Render("ACTIVE WORKSPACE:"), bold.Render(m.workspaceRoot), dim.Render("mounted at /workspace"),
		dim.Render("Profile:"), valStyle.Render(pName), valStyle.Render(osName+" / "+archName),
		dim.Render("Runtime:"), valStyle.Render(rtEngine),
		dim.Render("Storage:"), valStyle.Render(homeMode),
	)

	s += heroBox.Render(heroContent) + "\n\n"

	// ── Container State Details ──
	s += section.Render("Container Details:") + "\n"
	s += fmt.Sprintf("  Target:    %s (%s)\n", bold.Render(cName), statusStr)

	if m.imageTag != "" {
		imgPresence := warnStyle.Render("[not built]")
		if m.imagePresent {
			imgPresence = goodStyle.Render("[present]")
		}
		s += fmt.Sprintf("  Image:     %s %s\n", valStyle.Render(m.imageTag), imgPresence)
	}

	if m.profile != nil {
		s += fmt.Sprintf("  Profile:   %s | OS: %s (%s) | GUI: %s | Home: %s\n",
			valStyle.Render(m.profile.Name),
			valStyle.Render(m.profile.OS),
			valStyle.Render(m.profile.Arch),
			valStyle.Render(m.profile.GuiMode),
			valStyle.Render(m.profile.HomeMode),
		)
		if !m.configLoaded {
			s += "  Config:    " + warnStyle.Render("defaults — no config") + "\n"
		}
	}

	// ── Network & Ports ──
	if m.profile != nil {
		netMode := m.profile.NetworkMode
		if netMode == "" {
			netMode = "host"
		}
		portsDesc := "(none)"
		if len(m.profile.Ports) > 0 {
			portsDesc = strings.Join(m.profile.Ports, ", ")
		}
		s += "\n" + section.Render("Network & Ports:") + "\n"
		s += fmt.Sprintf("  Mode:      %s | Ports: %s\n", valStyle.Render(netMode), valStyle.Render(portsDesc))
	}

	// ── Storage Architecture ──
	if m.profile != nil {
		s += "\n" + section.Render("Storage Architecture:") + "\n"
		storageMode := m.profile.HomeMode
		if storageMode == "" {
			storageMode = "isolated"
		}
		containerHome := "/home/user"
		if m.host != nil && m.host.Username != "" {
			containerHome = fmt.Sprintf("/home/%s", m.host.Username)
		}
		volDesc := storageMode
		if storageMode == "isolated" {
			volName := config.HomeVolumeName(m.profile.ContainerName)
			volDesc = fmt.Sprintf("isolated (volume: %s)", volName)
		} else if storageMode == "host" {
			hostHome := m.workspaceRoot
			if m.host != nil && m.host.HomeDir != "" {
				hostHome = m.host.HomeDir
			}
			volDesc = fmt.Sprintf("host (%s)", hostHome)
		} else if storageMode == "none" {
			volDesc = "none (ephemeral container rootfs)"
		}
		s += fmt.Sprintf("  Mode:      %s\n", valStyle.Render(volDesc))
		if m.storagePath != "" {
			s += fmt.Sprintf("  Host Path: %s -> %s\n", valStyle.Render(m.storagePath), valStyle.Render(containerHome))
		} else if storageMode == "isolated" {
			s += fmt.Sprintf("  Host Path: %s -> %s\n", dim.Render("(created on container start)"), valStyle.Render(containerHome))
		} else if storageMode == "none" {
			s += fmt.Sprintf("  Host Path: %s -> %s\n", dim.Render("(ephemeral rootfs)"), valStyle.Render(containerHome))
		}
		s += fmt.Sprintf("  Workspace: %s -> /workspace\n", dim.Render(m.workspaceRoot))
	}

	// ── Container Modules ──
	if len(m.services) > 0 {
		s += "\n" + section.Render(fmt.Sprintf("Container Modules (%s):", cName)) + "\n"
		s += fmt.Sprintf("  %-12s  %-16s  %-28s  %s\n", "STATUS", "MODULE", "ACCESS URL", "DESCRIPTION")
		for _, svc := range m.services {
			statusLabel := dim.Render("○ stopped")
			if svc.Running {
				statusLabel = goodStyle.Render("● running")
			} else if !svc.Enabled {
				statusLabel = dim.Render("◌ disabled")
			}
			accessURL := svc.AccessURL
			if accessURL == "" {
				accessURL = svc.CalcAccessURL()
			}
			if accessURL == "" {
				accessURL = "-"
			}
			pad := 14 - lipgloss.Width(statusLabel)
			if pad < 2 {
				pad = 2
			}
			desc := svc.CleanDesc()
			s += fmt.Sprintf("  %s%s%-16s  %-28s  %s\n", statusLabel, strings.Repeat(" ", pad), svc.Name, accessURL, desc)
		}
	}

	// ── Host Environment Box ──
	s += "\n" + section.Render("Host Environment:") + "\n"
	if m.host != nil {
		rt := fmt.Sprintf("%s (%s)", m.host.RuntimeName, m.host.RuntimeBin)
		if m.profile != nil && m.profile.Runtime != "" && m.profile.Runtime != m.host.RuntimeName {
			rt = fmt.Sprintf("%s -> active engine: %s (%s)", m.profile.Runtime, m.host.RuntimeName, m.host.RuntimeBin)
		}
		gpu := "No DRI"
		if m.host.HasNvidiaCDI {
			gpu = "NVIDIA (CDI)"
		} else if m.host.HasDRI {
			gpu = "DRI / Direct Rendering"
		}
		audio := "Disabled"
		if m.host.HasPulseSocket {
			audio = "PipeWire/PulseAudio Active"
		}
		wayland := "Disabled"
		if m.host.HasWayland {
			wayland = "Active"
		}
		s += fmt.Sprintf("  Runtime:   %s\n", valStyle.Render(rt))
		s += fmt.Sprintf("  Hardware:  GPU: %s | Audio: %s | KVM: %t | Wayland: %s\n",
			valStyle.Render(gpu), valStyle.Render(audio), m.host.HasKVM, valStyle.Render(wayland))
	}
	s += fmt.Sprintf("  Root:      %s\n", dim.Render(m.workspaceRoot))

	// ── Key Actions ──
	s += "\n" + section.Render("Quick Actions & Navigation:") + "\n"
	shortcut := func(k, desc string) string {
		return fmt.Sprintf("  [%s] %s\n", keyStyle.Render(k), desc)
	}
	s += shortcut("r", "Run / Attach Container (opens interactive shell session)")
	s += shortcut("u", "Run & Update Container Packages (starts container and upgrades OS/software)")
	s += shortcut("v", "Start / Verify Container Modules (launches and checks container modules)")
	s += shortcut("s", "Stop Container")
	s += shortcut("b", "Back up container storage (embedded spod store to .ws/backups)")
	s += shortcut("c", "Recreate Container (re-spawns container while preserving volume)")
	s += shortcut("m", "Runtime Selector (interactive menu with engine details & implications)")
	s += shortcut("o", "Operating Systems (browse & set active default OS)")
	s += shortcut("t", "Templates & Eject (browse & copy embedded Containerfiles/scripts)")
	s += shortcut("e", "Configuration Editor & Profile Inspector")
	s += shortcut("l", "Logs (live view of ws's own CLI/TUI/web log, filter by level & source)")
	s += shortcut("w", "Interactive Setup Wizard (huh)")
	s += shortcut("q", "Quit")

	if m.statusMessage != "" {
		s += "\n" + goodStyle.Render("Notice: "+m.statusMessage) + "\n"
	}

	if m.width > 8 {
		return lipgloss.NewStyle().Width(m.width - 4).Render(s)
	}
	return s
}

func (m HomeModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("ws")
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	bold := lipgloss.NewStyle().Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	goodStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true)
	badStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Bold(true)

	versionLabel := m.version
	if m.spodVersion != "" {
		versionLabel += " · spod " + m.spodVersion
	}

	cName := config.DefaultContainerName(m.workspaceRoot)
	if m.profile != nil && m.profile.ContainerName != "" {
		cName = m.profile.ContainerName
	}
	statusStr := badStyle.Render("● STOPPED")
	if m.containerStatus.Running {
		statusStr = goodStyle.Render("● RUNNING")
	}

	targetPill := fmt.Sprintf("[%s %s]", bold.Render(cName), statusStr)

	header := fmt.Sprintf("%s %s  %s  %s",
		title,
		dim.Render("("+versionLabel+")"),
		targetPill,
		dim.Render("[↑/↓ Scroll • "+keyStyle.Render("r")+" Run • "+keyStyle.Render("q")+" Quit]"),
	)

	body := m.renderBody()
	if !m.ready || m.height <= 0 {
		return lipgloss.NewStyle().Padding(0, 2).Render(header + "\n\n" + body)
	}

	m.viewport.SetContent(body)
	scrollPct := int(m.viewport.ScrollPercent() * 100)
	footer := dim.Render(fmt.Sprintf("── %d%% ── (Use ↑/↓, j/k, PgUp/PgDn, or Mouse Wheel to scroll)", scrollPct))

	return lipgloss.NewStyle().Padding(0, 2).Render(header + "\n" + m.viewport.View() + "\n" + footer)
}

func (m HomeModel) SetSize(width, height int) HomeModel {
	m.width = width
	m.height = height
	vpWidth := width - 4
	if vpWidth < 20 {
		vpWidth = 20
	}
	vpHeight := height - 3
	if vpHeight < 5 {
		vpHeight = 5
	}
	m.viewport.Width = vpWidth
	m.viewport.Height = vpHeight
	m.viewport.SetContent(m.renderBody())
	m.ready = true
	return m
}
