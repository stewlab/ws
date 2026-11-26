package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/template"
)

// DistrosModel displays available distributions and allows building images or exporting templates.
type DistrosModel struct {
	distros  []osinfo.OS
	cursor   int
	message  string
	wsRoot   string
	width    int
	height   int
	viewport viewport.Model
	ready    bool
}

// NewDistrosModel initializes the distros view.
func NewDistrosModel(wsRoot string) DistrosModel {
	vp := viewport.New(80, 20)
	vp.MouseWheelEnabled = true
	return DistrosModel{
		distros:  osinfo.List(),
		cursor:   0,
		wsRoot:   wsRoot,
		viewport: vp,
	}
}

func (m DistrosModel) Init() tea.Cmd {
	return nil
}

func (m DistrosModel) Update(msg tea.Msg) (DistrosModel, tea.Cmd) {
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
			if m.cursor < len(m.distros)-1 {
				m.cursor++
			}
		case "enter":
			selected := m.distros[m.cursor]
			cfg, err := config.Load("", m.wsRoot)
			if err == nil {
				cfg.Defaults.OS = selected.ID
				savePath := filepath.Join(m.wsRoot, ".ws", "config.toml")
				if cfg.LoadedPath != "" {
					savePath = cfg.LoadedPath
				}
				_ = cfg.Save(savePath)
				m.message = fmt.Sprintf("✓ Set active default OS to %s (%s)", selected.Name, selected.ID)
			}
		case "e":
			// Eject/export selected distro template
			selected := m.distros[m.cursor]
			dest := ".ws/container"
			files, err := template.Export(template.ExportOptions{
				TargetDir: dest,
				Category:  selected.ID,
				Overwrite: true,
			})
			if err != nil {
				m.message = fmt.Sprintf("Error exporting %s: %v", selected.Name, err)
			} else {
				m.message = fmt.Sprintf("Successfully exported %d files for %s into %s/", len(files), selected.Name, dest)
			}
		}
	}
	return m, nil
}

func (m DistrosModel) renderBody() string {
	section := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	selStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#00FFAF")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	bold := lipgloss.NewStyle().Bold(true)

	s := section.Render("Available Operating Systems (Use ↑/↓ to navigate):") + "\n\n"

	for i, d := range m.distros {
		prefix := "  "
		nameStr := bold.Render(d.Name)
		if i == m.cursor {
			prefix = selStyle.Render("▶ ")
			nameStr = selStyle.Render(d.Name)
		}
		s += fmt.Sprintf("%s%s (%s) — %s\n", prefix, nameStr, dim.Render(d.ID), d.Description)
		s += fmt.Sprintf("     Base: %s | Pkg: %s | Shell: %s | Arches: %s\n\n",
			dim.Render(d.BaseImage), d.PackageManager, d.DefaultShell, strings.Join(d.SupportedArches, ", "))
	}

	s += section.Render("Actions:") + "\n"
	s += fmt.Sprintf("  [%s] Set Selected OS as Active Default   [%s] Export Templates   [%s] Dashboard\n",
		keyStyle.Render("Enter"), keyStyle.Render("e"), keyStyle.Render("Esc / q"))

	if m.message != "" {
		s += "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true).Render("Notice: "+m.message) + "\n"
	}
	if m.width > 8 {
		return lipgloss.NewStyle().Width(m.width - 4).Render(s)
	}
	return s
}

func (m DistrosModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("Container Operating Systems")
	body := m.renderBody()
	if !m.ready || m.height <= 0 {
		return lipgloss.NewStyle().Padding(0, 2).Render(title + "\n\n" + body)
	}
	m.viewport.SetContent(body)
	// Ensure cursor stays visible in viewport
	targetLine := m.cursor * 3
	if targetLine < m.viewport.YOffset {
		m.viewport.SetYOffset(targetLine)
	} else if targetLine+3 > m.viewport.YOffset+m.viewport.Height {
		m.viewport.SetYOffset(targetLine + 3 - m.viewport.Height)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(title + "\n" + m.viewport.View())
}

func (m DistrosModel) SetSize(width, height int) DistrosModel {
	m.width = width
	m.height = height
	vpW := width - 4
	if vpW < 20 {
		vpW = 20
	}
	vpH := height - 2
	if vpH < 5 {
		vpH = 5
	}
	m.viewport.Width = vpW
	m.viewport.Height = vpH
	m.viewport.SetContent(m.renderBody())
	m.ready = true
	return m
}
