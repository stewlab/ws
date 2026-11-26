package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"ws/internal/template"
)

// TemplatesModel displays embedded templates and provides interactive export/eject.
type TemplatesModel struct {
	categories []templateCategory
	cursor     int
	message    string
	wsRoot     string
	width      int
	height     int
	viewport   viewport.Model
	ready      bool
}

type templateCategory struct {
	ID          string
	Title       string
	Description string
}

// NewTemplatesModel initializes the template manager view.
func NewTemplatesModel(wsRoot string) TemplatesModel {
	vp := viewport.New(80, 20)
	vp.MouseWheelEnabled = true
	return TemplatesModel{
		categories: []templateCategory{
			{"all", "All Templates", "Exports full suite of distros, configs, and Wayland kiosk scripts"},
			{"config", "Default config.toml", "Exports clean, commented configuration template to .ws/config.toml"},
			{"server", "Server Appliance Profile (.ws/config.toml)", "Exports declarative Server Appliance config (Borg SSH, Ollama, sccache, Forgejo, Registry)"},
			{"common", "Common Kiosk & Entrypoint Scripts", "Exports ws-sway, ws-labwc, ws-cage, ws-clipboard, and entrypoint"},
			{"arch", "Arch Linux Template", "Containerfile, pacman packages.txt, and AUR packages list"},
			{"ubuntu", "Ubuntu 24.04 LTS Template", "Containerfile and apt package manifests"},
			{"fedora", "Fedora 41 Template", "Containerfile and dnf package manifests"},
			{"alpine", "Alpine Linux 3.20 Template", "Lightweight musl Containerfile and apk package manifests"},
			{"freebsd", "FreeBSD 14.2 Template", "Containerfile and pkg package manifests for FreeBSD userland"},
		},
		cursor:   0,
		wsRoot:   wsRoot,
		viewport: vp,
	}
}

func (m TemplatesModel) Init() tea.Cmd {
	return nil
}

func (m TemplatesModel) Update(msg tea.Msg) (TemplatesModel, tea.Cmd) {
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
			if m.cursor < len(m.categories)-1 {
				m.cursor++
			}
		case "e", "enter":
			selected := m.categories[m.cursor]
			dest := ".ws/container"
			if selected.ID == "config" {
				dest = ".ws/config.toml"
			} else if selected.ID == "server" {
				dest = ".ws"
			}
			files, err := template.Export(template.ExportOptions{
				TargetDir: dest,
				Category:  selected.ID,
				Overwrite: true,
			})
			if err != nil {
				m.message = fmt.Sprintf("Error exporting %s: %v", selected.Title, err)
			} else {
				m.message = fmt.Sprintf("✓ Successfully copied %d files for '%s' to %s", len(files), selected.Title, dest)
			}
		}
	}
	return m, nil
}

func (m TemplatesModel) renderBody() string {
	section := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	selStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#00FFAF")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	bold := lipgloss.NewStyle().Bold(true)

	s := section.Render("Select Template Category to Eject / Copy (Use ↑/↓, Enter to Copy):") + "\n\n"

	for i, c := range m.categories {
		prefix := "  "
		titleStr := bold.Render(c.Title)
		if i == m.cursor {
			prefix = selStyle.Render("▶ ")
			titleStr = selStyle.Render(c.Title)
		}
		s += fmt.Sprintf("%s%s\n", prefix, titleStr)
		s += fmt.Sprintf("     %s\n", dim.Render(c.Description))
	}

	s += "\n" + section.Render("Controls:") + "\n"
	s += fmt.Sprintf("  [%s] Copy / Eject Selected Template   [%s] Return to Dashboard\n",
		keyStyle.Render("Enter / e"), keyStyle.Render("Esc / q"))

	if m.message != "" {
		s += "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")).Bold(true).Render("Notice: "+m.message) + "\n"
	}
	if m.width > 8 {
		return lipgloss.NewStyle().Width(m.width - 4).Render(s)
	}
	return s
}

func (m TemplatesModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("Embedded Container Templates & Ejector")
	body := m.renderBody()
	if !m.ready || m.height <= 0 {
		return lipgloss.NewStyle().Padding(0, 2).Render(title + "\n\n" + body)
	}
	m.viewport.SetContent(body)
	targetLine := m.cursor * 2
	if targetLine < m.viewport.YOffset {
		m.viewport.SetYOffset(targetLine)
	} else if targetLine+3 > m.viewport.YOffset+m.viewport.Height {
		m.viewport.SetYOffset(targetLine + 3 - m.viewport.Height)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(title + "\n" + m.viewport.View())
}

func (m TemplatesModel) SetSize(width, height int) TemplatesModel {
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
