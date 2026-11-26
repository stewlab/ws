package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// TokenFilePath returns the path to the persistent workspace access token (.ws/token).
func TokenFilePath(wsRoot string) string {
	if wsRoot == "" {
		wsRoot = "."
	}
	return filepath.Join(wsRoot, ".ws", "token")
}

// ReadWorkspaceToken reads .ws/token if it exists, or returns an empty string.
func ReadWorkspaceToken(wsRoot string) string {
	if envTok := strings.TrimSpace(os.Getenv("WS_AUTH_TOKEN")); len(envTok) >= 16 {
		return envTok
	}
	data, err := os.ReadFile(TokenFilePath(wsRoot))
	if err != nil {
		return ""
	}
	tok := strings.TrimSpace(string(data))
	if len(tok) >= 16 {
		return tok
	}
	return ""
}

// EnsureWorkspaceToken returns the existing workspace token in .ws/token, or generates and saves a new 32-char hex token.
func EnsureWorkspaceToken(wsRoot string) (string, error) {
	if tok := ReadWorkspaceToken(wsRoot); tok != "" {
		return tok, nil
	}
	return RotateWorkspaceToken(wsRoot)
}

// RotateWorkspaceToken generates a new cryptographically random 32-char hex token and writes it to .ws/token (mode 0600).
func RotateWorkspaceToken(wsRoot string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	p := TokenFilePath(wsRoot)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return tok, nil
	}
	// Best-effort persistence, but still atomic: a crash must not leave a
	// half-written token file that authenticates nothing.
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok+"\n"), 0600); err != nil {
		return tok, nil
	}
	_ = os.Rename(tmp, p)
	return tok, nil
}
