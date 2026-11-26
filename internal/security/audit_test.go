package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ws/internal/testenv"
)

func TestSecurityAudit_DefaultLocalhostPasses(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[security]
default_exposure = "localhost"
sandbox = "standard"

[defaults]
home_mode = "isolated"
network_mode = "private"
runtime = "STUB_RUNTIME"

[services.forgejo]
port = "3084"
exposure = "localhost"
data_paths = ["~/.forgejo"]

[tasks.backup-forgejo]
command = ["echo", "backup"]
`
	configToml = strings.Replace(configToml, "STUB_RUNTIME", testenv.StubRuntime(t, ""), 1)
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	rep, err := Audit(wsDir, "default", "")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}

	if !rep.Passed {
		t.Errorf("expected audit to pass for secure localhost config, findings: %+v", rep.Findings)
	}

	for _, f := range rep.Findings {
		if f.Severity == SeverityHigh {
			t.Errorf("unexpected high severity finding: %+v", f)
		}
	}
}

func TestSecurityAudit_DetectsHostHomeAndPortConflicts(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[defaults]
home_mode = "host"

[services.svc-a]
port = "3000"
exposure = "lan"

[services.svc-b]
port = "3000"
exposure = "localhost"
`
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}

	rep, err := Audit(wsDir, "default", "")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}

	if rep.Passed {
		t.Error("expected audit to fail because home_mode = 'host'")
	}

	hasHostHomeFinding := false
	hasPortConflictFinding := false
	hasLanExposedFinding := false

	for _, f := range rep.Findings {
		if f.ID == "sandbox.host_home" {
			hasHostHomeFinding = true
		}
		if f.ID == "network.port_conflict.svc-b" {
			hasPortConflictFinding = true
		}
		if f.ID == "network.lan_exposed.svc-a" {
			hasLanExposedFinding = true
		}
	}

	if !hasHostHomeFinding {
		t.Error("expected sandbox.host_home finding")
	}
	if !hasPortConflictFinding {
		t.Error("expected network.port_conflict.svc-b finding")
	}
	if !hasLanExposedFinding {
		t.Error("expected network.lan_exposed.svc-a finding")
	}
}

func TestSecurityAudit_FailsTruthfullyOnUnsupportedAndErrors(t *testing.T) {
	// 1. Strict sandbox on spod reports sandbox.strict_unsupported with SeverityHigh
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}
	cfgStrict := `
version = "1"
default_profile = "default"

[security]
sandbox = "strict"

[defaults]
runtime = "STUB_NO_STRICT"
`
	cfgStrict = strings.Replace(cfgStrict, "STUB_NO_STRICT", testenv.StubRuntime(t, "container 0.1"), 1)
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(cfgStrict), 0644); err != nil {
		t.Fatal(err)
	}
	rep, err := Audit(wsDir, "default", "")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if rep.Passed {
		t.Error("expected audit to fail for strict sandbox on spod")
	}
	var foundStrictFinding bool
	for _, f := range rep.Findings {
		if f.ID == "sandbox.strict_unsupported" && f.Severity == SeverityHigh {
			foundStrictFinding = true
		}
	}
	if !foundStrictFinding {
		t.Errorf("expected sandbox.strict_unsupported High severity finding, got: %+v", rep.Findings)
	}

	// 2. Unresolved profile reports profile.unresolved with SeverityHigh
	repNonexistent, err := Audit(wsDir, "nonexistent-profile-xyz", "")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if repNonexistent.Passed {
		t.Error("expected audit to fail for nonexistent profile")
	}
	var foundProfileFinding bool
	for _, f := range repNonexistent.Findings {
		if f.ID == "profile.unresolved" && f.Severity == SeverityHigh {
			foundProfileFinding = true
		}
	}
	if !foundProfileFinding {
		t.Errorf("expected profile.unresolved High severity finding, got: %+v", repNonexistent.Findings)
	}

	// 3. Invalid config file reports config.invalid with SeverityHigh
	badDir := t.TempDir()
	badDotWS := filepath.Join(badDir, ".ws")
	if err := os.MkdirAll(badDotWS, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDotWS, "config.toml"), []byte("this is not valid toml == =="), 0644); err != nil {
		t.Fatal(err)
	}
	repBad, err := Audit(badDir, "default", "")
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if repBad.Passed {
		t.Error("expected audit to fail for invalid config")
	}
	var foundConfigFinding bool
	for _, f := range repBad.Findings {
		if f.ID == "config.invalid" && f.Severity == SeverityHigh {
			foundConfigFinding = true
		}
	}
	if !foundConfigFinding {
		t.Errorf("expected config.invalid High severity finding, got: %+v", repBad.Findings)
	}
}
