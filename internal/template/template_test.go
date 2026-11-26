package template

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func withMockFS(t *testing.T, mock fs.FS) {
	t.Helper()
	SetFS(mock)
	t.Cleanup(func() { SetFS(nil) })
}

func TestListReportsEveryEmbeddedFile(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/config.toml":                           &fstest.MapFile{Data: []byte("# config")},
		"templates/common/entrypoint.sh":                  &fstest.MapFile{Data: []byte("#!/bin/sh"), Mode: 0755},
		"templates/images/os/arch/Containerfile":          &fstest.MapFile{Data: []byte("FROM arch")},
		"templates/images/os/arch/packages.txt":           &fstest.MapFile{Data: []byte("base")},
		"templates/images/os/freebsd/Containerfile":       &fstest.MapFile{Data: []byte("FROM freebsd")},
		"templates/images/kvm/backup-tools/Containerfile": &fstest.MapFile{Data: []byte("FROM alpine")},
	})

	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]TemplateInfo{}
	for _, info := range list {
		got[info.RelPath] = info
	}
	for _, want := range []string{
		"config.toml",
		"common/entrypoint.sh",
		"images/os/arch/Containerfile",
		"images/os/arch/packages.txt",
		"images/os/freebsd/Containerfile",
		"images/kvm/backup-tools/Containerfile",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("List is missing %s (got %d entries)", want, len(list))
		}
	}
	if got["images/os/arch/Containerfile"].Category != "images/os/arch" {
		t.Errorf("OS images must categorize as images/os/<id>, got %q", got["images/os/arch/Containerfile"].Category)
	}
	if got["images/kvm/backup-tools/Containerfile"].Category != "images/kvm/backup-tools" {
		t.Errorf("KVM images must categorize as images/kvm/<name>, got %q", got["images/kvm/backup-tools/Containerfile"].Category)
	}
	if got["common/entrypoint.sh"].Category != "common" {
		t.Errorf("common files must categorize as common, got %q", got["common/entrypoint.sh"].Category)
	}
}

// KVM image templates export by directory name with the prefix stripped, the
// same rule as profiles: `ws template export backup-tools <dir>` yields a
// build context holding Containerfile + packages.txt at its root.
func TestExportImageCategory(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/images/kvm/backup-tools/Containerfile": &fstest.MapFile{Data: []byte("FROM alpine")},
		"templates/images/kvm/backup-tools/packages.txt":  &fstest.MapFile{Data: []byte("borgbackup\n")},
		"templates/config.toml":                           &fstest.MapFile{Data: []byte("version = '1'")},
	})

	dest := t.TempDir()
	files, err := Export(ExportOptions{TargetDir: dest, Category: "backup-tools", Overwrite: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("expected Containerfile + packages.txt, got %v", files)
	}
	if _, err := os.Stat(filepath.Join(dest, "Containerfile")); err != nil {
		t.Fatalf("Containerfile must land at the destination root (prefix stripped): %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "images")); err == nil {
		t.Fatal("export must not keep the images/kvm/backup-tools/ prefix")
	}
}

// TestExportProfileCategoryIsGeneric covers the category-by-directory-name
// rule: any profiles/<name>/ exports as its own category with the prefix
// stripped, so a new profile template needs no export code.
func TestExportProfileCategoryIsGeneric(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/profiles/native/config.toml":  &fstest.MapFile{Data: []byte("version = '1'")},
		"templates/profiles/desktop/config.toml": &fstest.MapFile{Data: []byte("version = '1'")},
		"templates/profiles/server/ws.lua":       &fstest.MapFile{Data: []byte("-- server lua")},
		"templates/config.toml":                  &fstest.MapFile{Data: []byte("version = '1'")},
		"templates/common/entrypoint.sh":         &fstest.MapFile{Data: []byte("#!/bin/sh"), Mode: 0755},
	})

	dest := t.TempDir()
	files, err := Export(ExportOptions{TargetDir: dest, Category: "native", Overwrite: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("expected only the native profile's file, got %v", files)
	}
	if _, err := os.Stat(filepath.Join(dest, "config.toml")); err != nil {
		t.Fatalf("profile file must land at the destination root (prefix stripped): %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "profiles")); err == nil {
		t.Fatal("export must not keep the profiles/<name>/ prefix")
	}

	// A profile whose directory exists but whose category is spelled
	// differently must not leak other profiles' files.
	dest2 := t.TempDir()
	files2, err := Export(ExportOptions{TargetDir: dest2, Category: "server", Overwrite: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(files2) != 1 {
		t.Fatalf("expected only the server profile's file, got %v", files2)
	}
	if _, err := os.Stat(filepath.Join(dest2, "ws.lua")); err != nil {
		t.Fatalf("server ws.lua must land at the destination root: %v", err)
	}
}

func TestListCategorizesProfileTemplates(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/profiles/server/config.toml": &fstest.MapFile{Data: []byte("version = '1'")},
		"templates/profiles/server/ws.lua":      &fstest.MapFile{Data: []byte("-- server lua")},
	})

	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 profile templates, got %d", len(list))
	}
	for _, item := range list {
		if item.Category != "profiles/server" {
			t.Errorf("expected category 'profiles/server' for %s, got %q", item.RelPath, item.Category)
		}
	}
}

func TestReadReturnsEmbeddedContent(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/images/os/arch/Containerfile": &fstest.MapFile{Data: []byte("FROM arch")},
	})

	data, err := Read("images/os/arch/Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "FROM arch" {
		t.Errorf("Read returned %q", data)
	}

	if _, err := Read("images/os/nope/Containerfile"); err == nil {
		t.Error("Read must fail for a missing template")
	}
}

func TestExportWritesFilesAndRefusesOverwrite(t *testing.T) {
	withMockFS(t, fstest.MapFS{
		"templates/images/os/arch/Containerfile": &fstest.MapFile{Data: []byte("FROM arch"), Mode: 0644},
		"templates/images/os/arch/packages.txt":  &fstest.MapFile{Data: []byte("zig\n"), Mode: 0644},
		"templates/common/entrypoint.sh":         &fstest.MapFile{Data: []byte("#!/bin/sh"), Mode: 0755},
	})

	outDir := filepath.Join(t.TempDir(), "out")

	files, err := Export(ExportOptions{TargetDir: outDir, Category: "arch"})
	if err != nil {
		t.Fatal(err)
	}
	// Category exports stage the OS files plus the common helpers, and the
	// helpers land twice: under common/ and next to the OS files they serve.
	if len(files) != 4 {
		t.Fatalf("exporting category arch wrote %d files, want 4: %v", len(files), files)
	}
	for _, staged := range []string{
		filepath.Join("os", "arch", "Containerfile"),
		filepath.Join("os", "arch", "packages.txt"),
		filepath.Join("common", "entrypoint.sh"),
		filepath.Join("os", "arch", "entrypoint.sh"),
	} {
		if _, err := os.Stat(filepath.Join(outDir, staged)); err != nil {
			t.Errorf("export did not stage %s: %v", staged, err)
		}
	}

	cf, err := os.ReadFile(filepath.Join(outDir, "os", "arch", "Containerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if string(cf) != "FROM arch" {
		t.Errorf("exported Containerfile content is %q", cf)
	}
	pkgs, err := os.ReadFile(filepath.Join(outDir, "os", "arch", "packages.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pkgs), "zig") {
		t.Errorf("exported packages.txt content is %q", pkgs)
	}

	// Without Overwrite, existing files are skipped, not replaced or
	// errored on; with Overwrite everything is rewritten.
	skipped, err := Export(ExportOptions{TargetDir: outDir, Category: "arch"})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 0 {
		t.Errorf("re-export without Overwrite rewrote %d files: %v", len(skipped), skipped)
	}
	if _, err := Export(ExportOptions{TargetDir: outDir, Category: "arch", Overwrite: true}); err != nil {
		t.Fatalf("export with Overwrite failed: %v", err)
	}
}
