package tui

import (
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"ws/internal/config"
	"ws/internal/runtime"
	"ws/internal/runtimemod"
)

// RuntimeOption represents a container engine choice and its characteristics.
type RuntimeOption struct {
	ID           string
	Name         string
	Description  string
	Implications []string
	Available    bool
	DetailPath   string
}

// RuntimeModel manages the interactive runtime engine selection menu.
type RuntimeModel struct {
	wsRoot  string
	cfg     *config.Config
	host    *runtime.HostInfo
	options []RuntimeOption
	cursor  int
	message string
	width   int
	height  int
}

// NewRuntimeModel creates a new runtime selector view with probed host engines.
func NewRuntimeModel(wsRoot string, cfg *config.Config, host *runtime.HostInfo) RuntimeModel {
	options := probeRuntimeOptions()

	// Default cursor to current active runtime
	cursor := 0
	active := "auto"
	if cfg != nil && cfg.Defaults.Runtime != "" {
		active = cfg.Defaults.Runtime
	}
	for i, opt := range options {
		if opt.ID == active {
			cursor = i
			break
		}
	}

	return RuntimeModel{
		wsRoot:  wsRoot,
		cfg:     cfg,
		host:    host,
		options: options,
		cursor:  cursor,
	}
}

func probeRuntimeOptions() []RuntimeOption {
	isLinux := goruntime.GOOS == "linux"

	opts := []RuntimeOption{
		{
			ID:          "auto",
			Name:        "Auto Detect",
			Description: "Uses the embedded spod engine on Linux; the highest-priority discovered runtime module elsewhere.",
			Implications: []string{
				"Linux: embedded spod (rootless, host networking).",
				"Other platforms: the first available runtime module by priority.",
				"Pick a module explicitly for capability-specific behavior.",
			},
			Available:  true,
			DetailPath: "dynamic engine resolution",
		},
		{
			ID:          "spod",
			Name:        "spod (embedded, rootless)",
			Description: "Apache-2.0 engine compiled into the ws binary: pulls and builds OCI images and runs containers through Linux user namespaces — no daemon, no root.",
			Implications: []string{
				"Runs as your host UID/GID (keep-id); workspace files stay writable.",
				"Host networking only; no cgroup/PID limits or shm sizing.",
				"Builds keep no layer cache and drop file capabilities (setcap).",
				"Binds /dev/snd, DRI nodes, Wayland sockets; no NVIDIA CDI.",
				"Linux only, with unprivileged user namespaces.",
			},
			Available:  isLinux,
			DetailPath: "embedded in ws binary (Linux only)",
		},
	}

	// Discovered runtime modules, in probe order: the shipped set and any
	// user/workspace definitions differ only by source.
	defs, err := runtimemod.Discover("")
	if err == nil {
		for _, def := range runtimemod.SortedByPriority(defs) {
			if !def.SupportsPlatform(goruntime.GOOS) {
				continue
			}
			implications := []string{def.Description}
			if def.Capabilities.KeepIDFallback != "" {
				implications = append(implications, "User mapping fallback: "+def.Capabilities.KeepIDFallback)
			}
			implications = append(implications, "Capabilities: "+capabilitySummary(def.Capabilities))
			path, available := runtimemod.ResolveBinaryPath(def)
			if !available {
				path = "not found on PATH"
			}
			opts = append(opts, RuntimeOption{
				ID:           def.ID,
				Name:         def.Name + " (runtime module)",
				Description:  def.Description,
				Implications: implications,
				Available:    available,
				DetailPath:   path,
			})
		}
	}

	if envBin := os.Getenv("WS_RUNTIME_BIN"); envBin != "" {
		preferred := runtime.Preference(os.Getenv("WS_RUNTIME"), envBin)
		resolved, resolveErr := runtime.DetectHost(preferred)
		detailPath := envBin
		if resolveErr == nil {
			detailPath = resolved.RuntimeBin
		}
		opts = append(opts, RuntimeOption{
			ID:          preferred,
			Name:        "Custom Runtime ($WS_RUNTIME_BIN)",
			Description: fmt.Sprintf("Runs the binary at %s with the argument dialect of the identified runtime module.", envBin),
			Implications: []string{
				"Set through the WS_RUNTIME_BIN environment variable.",
				"The module is inferred from the binary name and --version output.",
			},
			Available:  resolveErr == nil,
			DetailPath: detailPath,
		})
	}

	return opts
}

// capabilitySummary renders the enabled capabilities of a module compactly.
func capabilitySummary(caps runtimemod.CapabilitySet) string {
	var enabled []string
	for k, v := range caps.Flags {
		if v {
			enabled = append(enabled, k)
		}
	}
	sort.Strings(enabled)
	if len(enabled) == 0 {
		return "(none)"
	}
	return strings.Join(enabled, ", ")
}

func (m RuntimeModel) Init() tea.Cmd {
	return nil
}

func (m RuntimeModel) Update(msg tea.Msg) (RuntimeModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.options)-1 {
				m.cursor++
			}
		case "enter":
			selected := m.options[m.cursor]
			if m.cfg != nil {
				m.cfg.Defaults.Runtime = selected.ID
				m.cfg.Defaults.RuntimeBin = ""
				savePath := filepath.Join(m.wsRoot, ".ws", "config.toml")
				if m.cfg.LoadedPath != "" {
					savePath = m.cfg.LoadedPath
				}
				_ = m.cfg.Save(savePath)

				// Re-resolve active host info
				if host, err := runtime.DetectHost(selected.ID); err == nil {
					m.host = host
					m.message = fmt.Sprintf("✓ Switched runtime to '%s'. Resolved engine: %s (%s)", selected.ID, host.RuntimeName, host.RuntimeBin)
				} else {
					m.host = nil
					m.message = fmt.Sprintf("Runtime '%s' unavailable: %v (selection saved)", selected.ID, err)
				}
			}
		}
	}
	return m, nil
}

func (m RuntimeModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("Container Runtime Selector")
	section := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	selStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#00FFAF")).Bold(true)
	activeBadge := lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#04B575")).Bold(true).Render(" ACTIVE ")
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	bold := lipgloss.NewStyle().Bold(true)
	availOk := lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Render("✓ Available")
	availNo := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Render("✗ Not found")

	s := title + "  " + dim.Render("[↑/↓ Navigate • Enter Select • Esc Back]") + "\n\n"

	currentActive := "auto"
	if m.cfg != nil && m.cfg.Defaults.Runtime != "" {
		currentActive = m.cfg.Defaults.Runtime
	}

	// Compact list: each option fits neatly on 1 line
	for i, opt := range m.options {
		prefix := "  "
		nameStr := bold.Render(opt.Name)
		if i == m.cursor {
			prefix = selStyle.Render("▶ ")
			nameStr = selStyle.Render(opt.Name)
		}

		availText := availOk
		if !opt.Available {
			availText = availNo
		}
		if opt.DetailPath != "" && opt.Available {
			availText += dim.Render(fmt.Sprintf(" (%s)", opt.DetailPath))
		}

		activeIndicator := ""
		if opt.ID == currentActive {
			activeIndicator = " " + activeBadge
		}

		s += fmt.Sprintf("%s%-38s %s%s\n", prefix, nameStr, availText, activeIndicator)
	}

	// Dynamic details panel adapted to available terminal height
	selected := m.options[m.cursor]
	boxWidth := 74
	if m.width > 10 {
		boxWidth = m.width - 6
		if boxWidth > 90 {
			boxWidth = 90
		}
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(0, 1).
		Width(boxWidth)

	boxContent := section.Render(fmt.Sprintf("What happens when '%s' is selected:", selected.Name)) + "\n"
	boxContent += bold.Render(selected.Description) + "\n"

	// Determine how many implications to display based on terminal height
	maxImplications := len(selected.Implications)
	if m.height > 0 && m.height < 26 {
		maxImplications = 2
	} else if m.height > 0 && m.height < 30 {
		maxImplications = 3
	}

	if maxImplications > 0 {
		boxContent += dim.Render("Details:") + "\n"
		for idx, imp := range selected.Implications {
			if idx >= maxImplications {
				break
			}
			boxContent += fmt.Sprintf("  • %s\n", imp)
		}
	}

	s += "\n" + boxStyle.Render(boxContent) + "\n\n"

	// Compact 1-line action footer
	s += fmt.Sprintf("  [%s] Apply & Save   [%s] Dashboard   [%s] Custom Engine (--runtime /path/to/bin)",
		keyStyle.Render("Enter"),
		keyStyle.Render("Esc / q"),
		dim.Render("Tip"))

	if m.message != "" {
		s += "\n  " + lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true).Render("Notice: "+m.message)
	}

	return lipgloss.NewStyle().Padding(1, 2).Render(s)
}

func (m RuntimeModel) SetSize(width, height int) RuntimeModel {
	m.width = width
	m.height = height
	return m
}
