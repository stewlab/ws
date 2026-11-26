package web

import (
	"regexp"
	"strings"
)

var ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\a\x1b]*(?:\a|\x1b\\)|\x1b[()][AB012]|\x1b[>=]`)

// stripANSI removes terminal control / escape sequences and normalizes CRLF -> LF for plain-text logs.
func stripANSI(s string) string {
	cleaned := ansiEscapeRE.ReplaceAllString(s, "")
	return strings.ReplaceAll(cleaned, "\r\n", "\n")
}

// normalizeInteractiveCommand rewrites known full-screen interactive commands (like bare `top` or `htop`)
// into single-snapshot batch invocations when executed through the one-shot /api/v1/exec endpoint.
func normalizeInteractiveCommand(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "top" {
		return "top -b -n 1 | head -n 35"
	}
	return raw
}

type ptyWSMessage struct {
	Type string `json:"type"` // "input", "resize"
	Data string `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}
