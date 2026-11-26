package runtime

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// StorageBackupDirs are the store subdirectories a storage backup archives:
// images, container state (metadata and root filesystems), and named
// volumes. trash (retained deletions), run (runtime sockets), and logs
// (reproducible diagnostics) are excluded — the backup is the safety net,
// so there is no reason to double its size with garbage.
var StorageBackupDirs = []string{"images", "containers", "volumes"}

// ArchiveStorage writes a gzipped tar of storeRoot's images, containers,
// and volumes to out, using paths relative to the store root so a restore
// can land in any store location. Symlinks are preserved with their
// targets; device and fifo nodes are recorded as entries but carry no
// payload (the runtime provides /dev nodes itself).
//
// Entries it cannot read — spod root filesystems carry uid-mapped files
// the invoking user cannot open — are skipped and counted in the returned
// skipped value rather than failing the whole backup; each skip names the
// path on stderr.
func ArchiveStorage(storeRoot string, out io.Writer) (files, skipped int, err error) {
	gw := gzip.NewWriter(out)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	for _, dir := range StorageBackupDirs {
		src := filepath.Join(storeRoot, dir)
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		err := filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				// Walk reports unreadable directories here; keep going so
				// one container's rootfs does not sink the whole backup.
				skipped++
				fmt.Fprintf(os.Stderr, "[ws] backup skipped %s: %v\n", path, walkErr)
				return nil
			}
			rel, err := filepath.Rel(storeRoot, path)
			if err != nil {
				return err
			}
			header, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			header.Name = filepath.ToSlash(rel)
			if info.IsDir() {
				header.Name += "/"
			}
			if info.Mode()&os.ModeSymlink != 0 {
				header.Typeflag = tar.TypeSymlink
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				header.Linkname = target
				files++
			}
			if !info.Mode().IsRegular() {
				if err := tw.WriteHeader(header); err != nil {
					return err
				}
				return nil
			}
			// Open before writing the header: an unreadable file must not
			// leave a payload-less entry behind that a restore would trip
			// over, nor a tar writer complaining about missing bytes.
			f, err := os.Open(path)
			if err != nil {
				skipped++
				fmt.Fprintf(os.Stderr, "[ws] backup skipped %s: %v\n", path, err)
				return nil
			}
			defer f.Close()
			if err := tw.WriteHeader(header); err != nil {
				return err
			}
			files++
			_, err = io.Copy(tw, f)
			return err
		})
		if err != nil {
			return files, skipped, fmt.Errorf("archiving %s: %w", dir, err)
		}
	}
	return files, skipped, tw.Close()
}

// RestoreStorage unpacks an ArchiveStorage archive into storeRoot. It
// returns the number of files written and the number of entries skipped:
// device and fifo nodes are not recreated (the runtime supplies /dev at
// container start), and their loss is reported rather than silent. Only
// entries under the known store directories are extracted, and paths
// cannot escape storeRoot.
func RestoreStorage(r io.Reader, storeRoot string) (files, skipped int, err error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return 0, 0, fmt.Errorf("reading archive: %w", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	allowed := func(name string) bool {
		for _, dir := range StorageBackupDirs {
			if name == dir || strings.HasPrefix(name, dir+"/") {
				return true
			}
		}
		return false
	}

	for {
		header, err := tr.Next()
		if err == io.EOF {
			return files, skipped, nil
		}
		if err != nil {
			return files, skipped, err
		}
		name := filepath.Clean(filepath.FromSlash(header.Name))
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) || !allowed(name) {
			return files, skipped, fmt.Errorf("archive entry outside the storage layout: %s", header.Name)
		}
		target := filepath.Join(storeRoot, name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, header.FileInfo().Mode().Perm()); err != nil {
				return files, skipped, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return files, skipped, err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, header.FileInfo().Mode().Perm())
			if err != nil {
				return files, skipped, err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return files, skipped, err
			}
			f.Close()
			files++
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return files, skipped, err
			}
			_ = os.Remove(target)
			if err := os.Symlink(header.Linkname, target); err != nil {
				return files, skipped, err
			}
			files++
		case tar.TypeLink:
			source := filepath.Clean(filepath.FromSlash(header.Linkname))
			if strings.HasPrefix(source, "..") || filepath.IsAbs(source) || !allowed(source) {
				return files, skipped, fmt.Errorf("archive hardlink target outside the storage layout: %s", header.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return files, skipped, err
			}
			_ = os.Remove(target)
			if err := os.Link(filepath.Join(storeRoot, source), target); err != nil {
				return files, skipped, err
			}
			files++
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			// Device and fifo nodes are deliberately not recreated; the
			// runtime provides /dev inside the container at start.
			skipped++
		default:
			skipped++
		}
	}
}
