package runtimemod

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEngineNameGate enforces the plugin-architecture epic's grep gate:
// engine names (podman/docker/nerdctl) appear ONLY as data, never as
// branching logic, in non-test Go sources. Comments are ignored; the
// allowlist covers legitimate data surfaces (legacy config/env key names,
// registry image references, well-known hostnames, the socket path
// contract, and the synthetic-fallback runtime id).
func TestEngineNameGate(t *testing.T) {
	engineName := regexp.MustCompile(`podman|nerdctl|docker`)
	allowed := regexp.MustCompile(`podman_mode|PODMAN_MODE|NESTED_PODMAN|docker\.io/|host\.docker\.internal|"podman", ""|MarkHidden\("podman"\)|"podman", "podman\.sock"|legacySyntheticName`)
	var violations []string
	root := filepath.Join("..", "..", "internal")
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if strings.Contains(filepath.ToSlash(path), "runtimemod") {
			// This package defines the module system itself; its registry
			// constant is the only engine-name literal allowed here.
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			code := line
			if idx := strings.Index(code, "//"); idx >= 0 {
				code = code[:idx]
			}
			if engineName.MatchString(code) && !allowed.MatchString(code) {
				violations = append(violations, filepath.ToSlash(path)+":"+itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Errorf("engine-name gate: %s", v)
	}
	if len(violations) > 0 {
		t.Errorf("engine names must live in runtime module definitions (templates/runtimes), not in Go logic")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
