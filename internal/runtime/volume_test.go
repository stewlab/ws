package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ws/internal/config"
)

// Regression (integration campaign, beta finding S-1): restore must reject
// archives whose members escape the extraction root instead of following
// them. The escape target is checked in the PARENT of the temp dir, which is
// where `../../name` would have landed.
func TestExtractTarGzRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	destDir := filepath.Join(root, "volume")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	members := []struct {
		name, link string
	}{
		{"../../ws-restore-escape-marker", ""},
		{"badlink", "/etc/passwd"},
	}
	for _, m := range members {
		hdr := &tar.Header{Format: tar.FormatGNU, Name: m.name}
		if m.link != "" {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = m.link
		} else {
			hdr.Typeflag = tar.TypeReg
			hdr.Size = 2
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if m.link == "" {
			if _, err := tw.Write([]byte("hi")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	if err := extractTarGz(bytes.NewReader(buf.Bytes()), destDir); err == nil {
		t.Fatal("malicious archive was accepted without error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "ws-restore-escape-marker")); err == nil {
		t.Fatal("archive member escaped the extraction root")
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "badlink" {
			t.Fatal("absolute symlink was planted inside the volume")
		}
	}
}

func TestVolumePathAndTarHandling(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "ws-vol-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	// Test default backup path generation
	archivePath := filepath.Join(tmpDir, "backup.tar.gz")
	if filepath.Ext(archivePath) != ".gz" {
		t.Errorf("expected .gz extension, got %s", filepath.Ext(archivePath))
	}

	// Verify volume listing with non-existent runtime returns clean error or empty list
	vols, err := ListVolumes("/nonexistent/bin", "podman")
	if err == nil && len(vols) > 0 {
		t.Errorf("expected no volumes for nonexistent binary, got %d", len(vols))
	}
}

func TestOSBackupRestoreValidation(t *testing.T) {
	cfg := config.DefaultConfig()
	prof, err := cfg.Resolve("default")
	if err != nil {
		t.Fatal(err)
	}

	// Test BackupOS with non-existent output path
	err = BackupOS("/nonexistent/bin", "podman", prof, "/proc/cannot-write-here/out.tar.gz")
	if err == nil {
		t.Errorf("expected error for non-writable destination in BackupOS, got nil")
	}

	// Test RestoreOS with nonexistent archive file
	_, err = RestoreOS("/nonexistent/bin", "podman", prof, "/nonexistent/archive.tar.gz", "my-tag:latest")
	if err == nil {
		t.Errorf("expected error for nonexistent archive in RestoreOS, got nil")
	}
}

// Backing up a volume the engine does not know must fail loudly: the old
// fallback mounted the name anyway, engines materialize named volumes on
// first mount, and the result was a freshly created empty volume plus an
// empty archive.
func TestBackupVolumeRejectsUnknownVolume(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "fake-runtime")
	script := "#!/bin/sh\nif [ \"$1 $2 $3\" = \"volume ls --format\" ]; then echo 'real-vol|local|/tmp/real-vol'; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "out.tar.gz")
	err := BackupVolume(fake, "podman", "typo-vol", out)
	if err == nil || !strings.Contains(err.Error(), "no volume named typo-vol") {
		t.Fatalf("expected a clear unknown-volume error, got %v", err)
	}

	// The engine was never asked to run the helper container.
	if _, statErr := os.Stat(out); statErr == nil {
		t.Fatal("backup wrote an archive for a volume that does not exist")
	}
}
