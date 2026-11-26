package module

import (
	"os"
	"path/filepath"
	"testing"

	"ws/internal/config"
)

// TestRemoteEnvGolden proves the generic [remotes.<name>.services] model
// injects byte-identical env values to the removed hard-coded injections
// (OLLAMA_HOST / SCCACHE_CACHED_SERVER / WS_REMOTE_REGISTRY / WS_REMOTE_GIT)
// for both the legacy five-key spelling and the new map.
func TestRemoteEnvGolden(t *testing.T) {
	wsRoot := t.TempDir()
	wsDir := filepath.Join(wsRoot, ".ws")
	if err := os.MkdirAll(wsDir, 0755); err != nil {
		t.Fatal(err)
	}

	legacy := `version = "1"

[remotes.lanbox]
url = "http://lanbox.local"
forgejo_port = "3084"
ollama_port = "11484"
registry_port = "5084"
sccache_port = "4284"
sites_port = "8084"
`
	modern := `version = "1"

[remotes.lanbox]
url = "http://lanbox.local"

[remotes.lanbox.services]
forgejo = "3084"
ollama = "11484"
registry = "5084"
sccache = "4284"
sites = "8084"
`

	want := map[string]string{
		"OLLAMA_HOST":           "http://lanbox.local:11484",
		"SCCACHE_CACHED_SERVER": "lanbox.local:4284",
		"WS_REMOTE_REGISTRY":    "lanbox.local:5084",
		"WS_REMOTE_GIT":         "http://lanbox.local:3084",
	}

	for _, tc := range []struct{ name, cfg string }{{"legacy", legacy}, {"modern", modern}} {
		t.Run(tc.name, func(t *testing.T) {
			cfgPath := filepath.Join(wsDir, "config.toml")
			if err := os.WriteFile(cfgPath, []byte(tc.cfg), 0644); err != nil {
				t.Fatal(err)
			}
			cfg, err := configLoadForTest(cfgPath, wsRoot)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			prof, err := cfg.Resolve("default")
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			for k, v := range want {
				if got := prof.Envs[k]; got != v {
					t.Errorf("%s = %q, want %q", k, got, v)
				}
			}
		})
	}
}

// TestRemoteEnvCustomModule proves a fixture module's [remote] section
// injects env through Resolve with zero module-specific Go code.
func TestRemoteEnvCustomModule(t *testing.T) {
	wsRoot := t.TempDir()
	wsDir := filepath.Join(wsRoot, ".ws")
	modDir := filepath.Join(wsDir, "modules", "probe")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "module.toml"), []byte(`name = "probe"
description = "remote fixture"

[remote]
port = "9999"

[remote.env]
PROBE_HOST = "http://{{host}}:{{port}}"
`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "config.toml"), []byte(`version = "1"

[remotes.lanbox]
url = "http://lanbox.local"

[remotes.lanbox.services]
probe = ""
`), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := configLoadForTest(filepath.Join(wsDir, "config.toml"), wsRoot)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got := prof.Envs["PROBE_HOST"]; got != "http://lanbox.local:9999" {
		t.Errorf("PROBE_HOST = %q, want %q", got, "http://lanbox.local:9999")
	}
}

// configLoadForTest loads a config file with the workspace context; the
// module package's init installs the RemoteEnvLookup bridge this flow
// exercises.
func configLoadForTest(path, wsRoot string) (*config.Config, error) {
	return config.Load(path, wsRoot)
}
