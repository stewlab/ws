// Package testenv provides shared test doubles for engine-dependent
// tests. It contains no production code and is imported only from _test
// files.
package testenv

import (
	"os"
	"path/filepath"
	"testing"
)

// StubRuntime writes a no-op executable and returns its absolute path.
// The name ends in ".test" so runtime call sites take their documented
// unit-test branches (e.g. the web exec path runs `sh -c` locally), and
// resolution identifies it as the docker-dialect synthetic runtime unless
// versionOutput matches a shipped module's probe.
func StubRuntime(t testing.TB, versionOutput string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "stub-runtime.test")
	script := "#!/bin/sh\n"
	if versionOutput != "" {
		script += "echo '" + versionOutput + "'\n"
	}
	script += "exit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatalf("writing stub runtime: %v", err)
	}
	return bin
}

// PinNativeSpod toggles the embedded-engine availability seam for the
// duration of the test, restoring the prior value afterwards. Tests use
// it to reproduce non-Linux resolution behavior on Linux.
func PinNativeSpod(t testing.TB, on bool) {
	t.Helper()
	prev := nativeSpod()
	setNativeSpod(on)
	t.Cleanup(func() { setNativeSpod(prev) })
}
