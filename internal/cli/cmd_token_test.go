package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenCommand_ShowAndRotate(t *testing.T) {
	wsDir := t.TempDir()
	cmd := newTokenCommand(wsDir)

	// 1. Initial token retrieval
	out1, err := executeCommand(cmd, "")
	if err != nil {
		t.Fatalf("ws token failed: %v", err)
	}
	tok1 := strings.TrimSpace(out1)
	if len(tok1) != 32 {
		t.Fatalf("expected 32-char hex token, got %q (len %d)", tok1, len(tok1))
	}

	// Verify .ws/token exists
	tokenPath := filepath.Join(wsDir, ".ws", "token")
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatalf("failed to read .ws/token: %v", err)
	}
	if strings.TrimSpace(string(data)) != tok1 {
		t.Errorf("token in file %q != stdout token %q", string(data), tok1)
	}

	// 2. Second read without rotate returns exact same token
	cmd = newTokenCommand(wsDir)
	out2, err := executeCommand(cmd, "")
	if err != nil {
		t.Fatalf("second ws token failed: %v", err)
	}
	tok2 := strings.TrimSpace(out2)
	if tok2 != tok1 {
		t.Errorf("expected stable token %q, got %q", tok1, tok2)
	}

	// 3. Rotate token
	cmd = newTokenCommand(wsDir)
	outRotate, err := executeCommand(cmd, "--rotate")
	if err != nil {
		t.Fatalf("ws token --rotate failed: %v", err)
	}
	if !strings.Contains(outRotate, "Rotated workspace access token") {
		t.Errorf("expected rotate message, got:\n%s", outRotate)
	}

	// 4. Verify token changed
	cmd = newTokenCommand(wsDir)
	out3, err := executeCommand(cmd, "")
	if err != nil {
		t.Fatalf("ws token after rotate failed: %v", err)
	}
	tok3 := strings.TrimSpace(out3)
	if tok3 == tok1 {
		t.Errorf("expected new token after rotate, but got same token %q", tok3)
	}
	if len(tok3) != 32 {
		t.Fatalf("expected 32-char hex token after rotate, got %q", tok3)
	}
}
