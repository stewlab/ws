package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/pelletier/go-toml/v2"
	"ws/internal/config"
)

// ConfigViewModel displays the current active configuration and profiles.
type ConfigViewModel struct {
	cfg      *config.Config
	viewport viewport.Model
	width    int
	height   int
	content  string
}

// NewConfigViewModel initializes the config inspector view.
func NewConfigViewModel(cfg *config.Config) ConfigViewModel {
	vp := viewport.New(80, 20)
	var content string
	if cfg != nil {
		data, err := toml.Marshal(cfg)
		if err == nil {
			content = string(data)
		} else {
			content = fmt.Sprintf("Error marshaling config: %v", err)
		}
	} else {
		content = "No configuration loaded."
	}
	vp.SetContent(content)

	return ConfigViewModel{
		cfg:      cfg,
		viewport: vp,
		content:  content,
	}
}

func (m ConfigViewModel) Init() tea.Cmd {
	return nil
}

func (m ConfigViewModel) Update(msg tea.Msg) (ConfigViewModel, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.viewport.Width = msg.Width - 4
		m.viewport.Height = msg.Height - 8
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k", "down", "j", "pgup", "pgdown":
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m ConfigViewModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("Configuration & Profile Inspector")
	section := lipgloss.NewStyle().Foreground(lipgloss.Color("#00D7D7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))

	path := "Default (Memory)"
	if m.cfg != nil && m.cfg.LoadedPath != "" {
		path = m.cfg.LoadedPath
	}

	s := title + "\n"
	s += fmt.Sprintf("  Loaded Config: %s\n\n", dim.Render(path))
	s += section.Render("Active Configuration TOML (↑/↓ to scroll):") + "\n"
	s += m.viewport.View() + "\n\n"
	s += fmt.Sprintf("  [%s] Return to Main Dashboard\n", keyStyle.Render("Esc / q"))

	return lipgloss.NewStyle().Padding(1, 2).Render(s)
}

func (m ConfigViewModel) SetSize(width, height int) ConfigViewModel {
	m.width = width
	m.height = height
	m.viewport.Width = width - 4
	m.viewport.Height = height - 8
	return m
}
