// Package ui centralizes ws's terminal styling for the CLI print surface
// (the TUI has its own lipgloss models). Styles downgrade to plain text
// automatically when stdout is not a terminal or NO_COLOR is set, so scripts
// and pipes never receive ANSI codes.
package ui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

var (
	// Ok marks success lines (green): "✓ Container packages updated".
	Ok = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	// Warn marks cautions the user should read (yellow).
	Warn = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	// Err marks failures and refusal reasons (red).
	Err = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	// Hint marks next-step guidance (cyan): "run 'ws init' to create one".
	Hint = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	// Dim de-emphasizes metadata lines (launching/attaching details).
	Dim = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	// Bold emphasizes the key identifier inside a message.
	Bold = lipgloss.NewStyle().Bold(true)
)

// Message renders a "[ws] <text>" line with the given style applied to the
// whole line. Kept as a helper so the prefix convention stays uniform.
func Message(style lipgloss.Style, format string, a ...any) string {
	return style.Render("[ws] " + fmt.Sprintf(format, a...))
}
