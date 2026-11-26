package runtime

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"ws/internal/template"
)

// TestResolvePathFormWithoutRegistry reproduces the darwin CI failure on
// linux: a test binary with NO embedded template FS and no engines on PATH
// must still resolve a runtime via the documented path form, without any
// module-registry dependence.
func TestResolvePathFormWithoutRegistry(t *testing.T) {
	prev := template.TemplateFS
	template.SetFS(fstest.MapFS{}) // empty registry: no builtin modules
	t.Cleanup(func() { template.SetFS(prev) })

	t.Setenv("WS_RUNTIME", "")
	t.Setenv("WS_RUNTIME_BIN", "")
	t.Setenv("PATH", t.TempDir()) // no podman/docker/nerdctl anywhere

	bin := filepath.Join(t.TempDir(), "stub-runtime.test")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	binGot, nameGot, def, err := Resolve("", bin)
	if err != nil {
		t.Fatalf("path-form resolution must not depend on the registry: %v", err)
	}
	if binGot != bin || nameGot != "docker" {
		t.Fatalf("got %q %q, want %q docker", binGot, nameGot, bin)
	}
	if def == nil {
		t.Fatal("synthetic docker definition expected")
	}

	// An explicit module id with an empty registry fails with the
	// discovered-modules error, not a silent fallback.
	if _, _, _, err := Resolve("", "docker"); err == nil {
		t.Fatal("explicit module id with an empty registry must error")
	}
}
