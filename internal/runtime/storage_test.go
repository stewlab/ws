package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A storage backup round-trips: everything under images/, containers/,
// and volumes/ is restored, and entries outside those directories are
// refused both when archiving and when restoring.
func TestStorageBackupRoundTrip(t *testing.T) {
	store := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(store, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("images/abc123/image.json", `{"Reference":"alpine:3.20"}`)
	_ = os.MkdirAll(filepath.Join(store, "images/abc123/rootfs/bin"), 0700)
	write("containers/ws-dev/container.json", `{"Name":"ws-dev"}`)
	write("containers/ws-dev/rootfs/etc/motd", "hello")
	write("volumes/ws-dev-home/_data/notes.txt", "persisted")
	if err := os.Symlink("/bin/busybox", filepath.Join(store, "images/abc123/rootfs/bin/sh")); err != nil {
		t.Fatal(err)
	}
	write("trash/junk", "excluded")
	write("logs/ws-dev.log", "excluded")
	write("run/ws-dev.attach", "excluded")

	var archive bytes.Buffer
	files, unreadable, err := ArchiveStorage(store, &archive)
	if err != nil {
		t.Fatal(err)
	}
	if unreadable != 0 {
		t.Fatalf("skipped %d entries; the fixture is fully readable", unreadable)
	}
	if files != 5 {
		t.Fatalf("archived %d files, want the 5 store entries (trash, logs, run excluded)", files)
	}

	restored := t.TempDir()
	got, skipped, err := RestoreStorage(bytes.NewReader(archive.Bytes()), restored)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 0 {
		t.Fatalf("skipped %d entries; the fixture has no special files", skipped)
	}
	if got != files {
		t.Fatalf("restored %d files, archived %d", got, files)
	}
	if link, err := os.Readlink(filepath.Join(restored, "images/abc123/rootfs/bin/sh")); err != nil || link != "/bin/busybox" {
		t.Fatalf("symlink not preserved: %q, %v", link, err)
	}
	for _, rel := range []string{
		"images/abc123/image.json",
		"containers/ws-dev/rootfs/etc/motd",
		"volumes/ws-dev-home/_data/notes.txt",
	} {
		data, err := os.ReadFile(filepath.Join(restored, rel))
		if err != nil {
			t.Fatalf("restored store missing %s: %v", rel, err)
		}
		if len(data) == 0 {
			t.Fatalf("restored %s is empty", rel)
		}
	}
	for _, rel := range []string{"trash/junk", "logs/ws-dev.log", "run/ws-dev.attach"} {
		if _, err := os.Stat(filepath.Join(restored, rel)); !os.IsNotExist(err) {
			t.Fatalf("excluded path %s was restored", rel)
		}
	}
}

// writeArchiveWithEntry builds a minimal gzip+tar containing a single
// regular file at the given name.
func writeArchiveWithEntry(out io.Writer, name, content string) error {
	gw := gzip.NewWriter(out)
	tw := tar.NewWriter(gw)
	header := &tar.Header{Name: name, Mode: 0600, Size: int64(len(content))}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gw.Close()
}

// An archive entry outside the storage layout must be refused, not
// extracted — a hostile archive cannot write into the store root or above.
func TestRestoreStorageRejectsEscapePaths(t *testing.T) {
	// Build an archive by hand with an entry named ../../escape.
	var archive bytes.Buffer
	if err := writeArchiveWithEntry(&archive, "../../escape", "owned"); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	if _, _, err := RestoreStorage(bytes.NewReader(archive.Bytes()), store); err == nil {
		t.Fatal("escape-path entry was accepted")
	}
	if _, err := os.Stat(filepath.Join(store, "escape")); !os.IsNotExist(err) {
		t.Fatal("escape path was written")
	}
}

// Files the invoking user cannot read — spod stores carry uid-mapped
// container rootfs files exactly like this — are skipped with a count
// instead of failing the whole backup.
func TestArchiveStorageSkipsUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything; the skip path would never trigger")
	}
	store := t.TempDir()
	write := func(rel, content string, mode os.FileMode) {
		p := filepath.Join(store, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("images/img1/image.json", `{"ok":true}`, 0600)
	write("containers/ws-dev/rootfs/etc/secret", "locked", 0000)

	var archive bytes.Buffer
	files, unreadable, err := ArchiveStorage(store, &archive)
	if err != nil {
		t.Fatal(err)
	}
	if files != 1 || unreadable != 1 {
		t.Fatalf("archived %d files, skipped %d; want 1 and 1", files, unreadable)
	}
}
