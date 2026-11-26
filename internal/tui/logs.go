package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ws/internal/logging"
)

// logsTickMsg triggers a periodic refresh of the log view.
type logsTickMsg struct{}

var (
	logLevels  = []string{"", "INFO", "WARN", "ERROR"}
	logSources = []string{"", "cli", "tui", "web"}
)

// LogsModel shows the shared application log (.ws/logs/ws.log) with level
// and source filters, live refresh and scrolling.
type LogsModel struct {
	wsRoot   string
	width    int
	height   int
	viewport viewport.Model
	ready    bool
	levelIdx int
	srcIdx   int
	follow   bool
	count    int
}

// NewLogsModel creates the logs view.
func NewLogsModel(wsRoot string) LogsModel {
	vp := viewport.New(80, 20)
	vp.MouseWheelEnabled = true
	return LogsModel{wsRoot: wsRoot, viewport: vp, follow: true}
}

func logsTick() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return logsTickMsg{} })
}

func (m LogsModel) renderBody() string {
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	levelStyle := map[string]lipgloss.Style{
		logging.LevelDebug: dim,
		logging.LevelInfo:  lipgloss.NewStyle().Foreground(lipgloss.Color("#04B575")),
		logging.LevelWarn:  lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true),
		logging.LevelError: lipgloss.NewStyle().Foreground(lipgloss.Color("#FF5F87")).Bold(true),
	}
	entries, err := logging.ReadEntries(m.wsRoot, 500, logLevels[m.levelIdx], logSources[m.srcIdx], "")
	if err != nil {
		return "Could not read log: " + err.Error()
	}
	if len(entries) == 0 {
		return dim.Render("No log entries yet. Run a command, then come back.")
	}
	width := m.viewport.Width
	var sb strings.Builder
	for _, e := range entries {
		ts := e.Time
		if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
			ts = t.Local().Format("01-02 15:04:05")
		}
		prefix := fmt.Sprintf("%s %s %s ", dim.Render(ts), levelStyle[e.Level].Render(fmt.Sprintf("%-5s", e.Level)), dim.Render(fmt.Sprintf("%-3s", e.Source)))
		sb.WriteString(lipgloss.NewStyle().Width(width).Render(prefix + e.Message))
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (m LogsModel) refresh() LogsModel {
	m.viewport.SetContent(m.renderBody())
	if m.follow {
		m.viewport.GotoBottom()
	}
	return m
}

func (m LogsModel) Update(msg tea.Msg) (LogsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case logsTickMsg:
		m = m.refresh()
		return m, logsTick()
	case tea.KeyMsg:
		switch msg.String() {
		case "f":
			m.levelIdx = (m.levelIdx + 1) % len(logLevels)
			m = m.refresh()
			return m, nil
		case "s":
			m.srcIdx = (m.srcIdx + 1) % len(logSources)
			m = m.refresh()
			return m, nil
		case "r":
			m = m.refresh()
			return m, nil
		case "G", "end":
			m.follow = true
			m.viewport.GotoBottom()
			return m, nil
		case "up", "k", "down", "j", "pgup", "pgdown", "home":
			m.follow = false
		}
	}
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	if m.viewport.AtBottom() {
		m.follow = true
	}
	return m, cmd
}

func (m LogsModel) View() string {
	title := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Render("ws logs")
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#626262"))
	key := lipgloss.NewStyle().Foreground(lipgloss.Color("#FFAF00")).Bold(true)
	lvl, src := logLevels[m.levelIdx], logSources[m.srcIdx]
	if lvl == "" {
		lvl = "all"
	}
	if src == "" {
		src = "all"
	}
	header := fmt.Sprintf("%s  %s  level:%s source:%s  %s",
		title, dim.Render(logging.AppLogPath(m.wsRoot)), key.Render(lvl), key.Render(src),
		dim.Render("["+key.Render("f")+" level • "+key.Render("s")+" source • "+key.Render("G")+" follow • "+key.Render("Esc")+" back]"))
	if !m.ready || m.height <= 0 {
		return lipgloss.NewStyle().Padding(0, 2).Render(header + "\n\n" + m.renderBody())
	}
	state := "paused (G to follow)"
	if m.follow {
		state = "following"
	}
	footer := dim.Render(fmt.Sprintf("── %d%% ── %s ── auto-refresh 2s", int(m.viewport.ScrollPercent()*100), state))
	return lipgloss.NewStyle().Padding(0, 2).Render(header + "\n" + m.viewport.View() + "\n" + footer)
}

func (m LogsModel) SetSize(width, height int) LogsModel {
	m.width = width
	m.height = height
	vpW := width - 4
	if vpW < 20 {
		vpW = 20
	}
	vpH := height - 3
	if vpH < 5 {
		vpH = 5
	}
	m.viewport.Width = vpW
	m.viewport.Height = vpH
	m.ready = true
	return m.refresh()
}
