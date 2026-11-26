package runtime

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ws/internal/config"
)

// volumeHelperImage is the helper container image; resolveContext points
// it at the configured [defaults] volume_helper_image on load.
var volumeHelperImage = config.DefaultVolumeHelperImage

// SetVolumeHelperImage overrides the volume helper image (called from the
// CLI once config is loaded).
func SetVolumeHelperImage(image string) {
	if image != "" {
		volumeHelperImage = image
	}
}

// VolumeInfo describes a container persistent volume.
type VolumeInfo struct {
	Name       string `json:"name"`
	Driver     string `json:"driver,omitempty"`
	Mountpoint string `json:"mountpoint,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	Size       string `json:"size,omitempty"`
	InUse      bool   `json:"in_use,omitempty"`
}

// VolumeExists reports whether the engine manages a named volume.
// An engine probe failure reports false: callers treat it as "no legacy
// volume" and the run proceeds with whatever data is on disk.
func VolumeExists(runtimeBin, runtimeName, volumeName string) bool {
	vols, err := ListVolumes(runtimeBin, runtimeName)
	if err != nil {
		return false
	}
	for _, v := range vols {
		if v.Name == volumeName {
			return true
		}
	}
	return false
}

// HomeVolumePath returns the host path where an isolated home's data lives:
// the configured directory for home_volume dir mode, otherwise the engine's
// mountpoint for the <container>-home named volume ("" when neither is
// known). host may be nil for profiles that never reach the engine.
func HomeVolumePath(h *HostInfo, p *config.ResolvedProfile) string {
	if p.HomeMode != "isolated" {
		return ""
	}
	if dir := p.HomeVolumeDir(); dir != "" {
		return dir
	}
	if h == nil {
		return ""
	}
	return InspectVolumeMountpoint(h.RuntimeBin, h.RuntimeName, config.HomeVolumeName(p.ContainerName), h.HomeDir)
}

// OSBackupMetadata records metadata inside an OS backup archive.
type OSBackupMetadata struct {
	Version       string    `json:"version"`
	BackupTime    time.Time `json:"backup_time"`
	ContainerName string    `json:"container_name"`
	VolumeName    string    `json:"volume_name"`
	OS            string    `json:"os"`
	Arch          string    `json:"arch"`
	ImageTag      string    `json:"image_tag"`
	GuiMode       string    `json:"gui_mode"`
	HomeMode      string    `json:"home_mode"`
}

// InspectVolumeMountpoint finds the host filesystem path where volume data is stored.
func InspectVolumeMountpoint(runtimeBin, runtimeName, volName, homeDir string) string {
	if vols, err := ListVolumes(runtimeBin, runtimeName); err == nil {
		for _, v := range vols {
			if v.Name == volName && v.Mountpoint != "" {
				return v.Mountpoint
			}
		}
	}
	if runtimeName == "spod" {
		spodRoot := os.Getenv("SPOD_ROOT")
		if spodRoot == "" && homeDir != "" {
			spodRoot = filepath.Join(homeDir, ".local", "share", "spod", "storage")
		}
		if spodRoot != "" {
			cand := filepath.Join(spodRoot, "volumes", volName, "_data")
			if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
				return cand
			}
		}
	}
	return ""
}

// ListVolumes queries the active container engine for managed volumes.
func ListVolumes(runtimeBin, runtimeName string) ([]VolumeInfo, error) {
	var list []VolumeInfo

	format := "{{.Name}}|{{.Driver}}|{{.Mountpoint}}"
	cmd := RuntimeCmd(runtimeBin, runtimeName, "volume", "ls", "--format", format)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing volumes: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		parts := strings.Split(l, "|")
		v := VolumeInfo{Name: parts[0]}
		if len(parts) > 1 {
			v.Driver = parts[1]
		}
		if len(parts) > 2 {
			v.Mountpoint = parts[2]
		}
		list = append(list, v)
	}
	return list, nil
}

// RemoveVolume deletes a persistent volume.
// RenameVolume renames an engine volume (podman/docker support it; spod's
// dialect does not and callers degrade to a warning). Callers use it so a
// container rename does not orphan its home volume under the old name.
func RenameVolume(runtimeBin, runtimeName, oldName, newName string) error {
	cmd := RuntimeCmd(runtimeBin, runtimeName, "volume", "rename", oldName, newName)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func RemoveVolume(runtimeBin, runtimeName, volumeName string, force bool) error {
	args := []string{"volume", "rm"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, volumeName)
	cmd := RuntimeCmd(runtimeBin, runtimeName, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// BackupVolume streams volume contents into a gzip-compressed tar archive.
func BackupVolume(runtimeBin, runtimeName, volumeName, outputPath string) error {
	// Validate before touching the filesystem: a volume the engine does
	// not know is an error, not an empty archive. The helper fallback
	// mounts by name and engines materialize named volumes on first
	// mount — a typo would silently create a stray volume.
	vols, err := ListVolumes(runtimeBin, runtimeName)
	if err != nil {
		return fmt.Errorf("listing volumes: %w", err)
	}
	found := false
	direct := ""
	for _, v := range vols {
		if v.Name != volumeName {
			continue
		}
		found = true
		if v.Mountpoint != "" {
			if fi, statErr := os.Stat(v.Mountpoint); statErr == nil && fi.IsDir() {
				direct = v.Mountpoint
			}
		}
		break
	}
	if !found {
		return fmt.Errorf("no volume named %s to back up (see 'ws volume list'; a profile's home volume is named <container>-home)", volumeName)
	}

	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0755); err != nil {
		return err
	}

	outFile, err := os.Create(absOut)
	if err != nil {
		return fmt.Errorf("creating backup file %s: %w", absOut, err)
	}
	defer outFile.Close()

	// Fast path: the engine told us the host mountpoint, so copy directly.
	if direct != "" {
		if err := createTarGz(direct, outFile); err == nil {
			return nil
		}
	}

	// Fallback to container helper streaming tar to stdout
	helperImage := volumeHelperImage
	cmd := RuntimeCmd(runtimeBin, runtimeName, "run", "--rm", "-v", volumeName+":/vdata:ro", helperImage, "tar", "-C", "/vdata", "-c", ".")

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = os.Stderr

	gw := gzip.NewWriter(outFile)
	defer gw.Close()

	copyErrCh := make(chan error, 1)
	go func() {
		_, err := io.Copy(gw, pr)
		copyErrCh <- err
	}()

	if err := cmd.Run(); err != nil {
		_ = pw.CloseWithError(err)
		return fmt.Errorf("volume streaming helper: %w", err)
	}
	_ = pw.Close()

	return <-copyErrCh
}

// RestoreVolume unpacks a tar or tar.gz archive into a container volume.
func RestoreVolume(runtimeBin, runtimeName, volumeName, inputPath string) error {
	absIn, err := filepath.Abs(inputPath)
	if err != nil {
		return err
	}
	inFile, err := os.Open(absIn)
	if err != nil {
		return fmt.Errorf("opening backup file %s: %w", absIn, err)
	}
	defer inFile.Close()

	// Direct unpack if host mountpoint is directly writable
	vols, _ := ListVolumes(runtimeBin, runtimeName)
	for _, v := range vols {
		if v.Name == volumeName && v.Mountpoint != "" {
			if fi, err := os.Stat(v.Mountpoint); err == nil && fi.IsDir() {
				if err := extractTarGz(inFile, v.Mountpoint); err == nil {
					return nil
				}
			}
		}
	}

	// Container helper receiving tar stream on stdin
	helperImage := volumeHelperImage
	cmd := RuntimeCmd(runtimeBin, runtimeName, "run", "--rm", "-i", "-v", volumeName+":/vdata", helperImage, "tar", "-C", "/vdata", "-xz", "-f", "-")

	cmd.Stdin = inFile
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// MigrateVolumeToDir copies an engine-managed named volume into a plain
// directory (home_volume dir mode). It reuses BackupVolume — including its
// helper-container fallback, which is what makes this work on VM-backed
// hosts where the engine mountpoint lives inside the VM — and extracts with
// the same traversal/symlink guards as a restore. File ownership is not
// preserved through the copy: the container's provisioning chowns the home
// on first boot, the same way it heals a fresh workspace bind mount.
func MigrateVolumeToDir(runtimeBin, runtimeName, volumeName, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "ws-volmigrate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, "volume.tar.gz")
	if err := BackupVolume(runtimeBin, runtimeName, volumeName, archive); err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	return extractTarGz(f, destDir)
}

// BackupDir archives a plain directory (a home_volume dir-mode home) into a
// gzip-compressed tar, the directory counterpart of BackupVolume.
func BackupDir(srcDir, outputPath string) error {
	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0755); err != nil {
		return err
	}
	outFile, err := os.Create(absOut)
	if err != nil {
		return fmt.Errorf("creating backup file %s: %w", absOut, err)
	}
	defer outFile.Close()
	return createTarGz(srcDir, outFile)
}

// RestoreDir unpacks a tar or tar.gz archive into a plain directory, the
// directory counterpart of RestoreVolume.
func RestoreDir(inputPath, destDir string) error {
	f, err := os.Open(inputPath)
	if err != nil {
		return fmt.Errorf("opening backup file %s: %w", inputPath, err)
	}
	defer f.Close()
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	return extractTarGz(f, destDir)
}

// BackupOS creates a portable OS environment bundle containing metadata, home volume, and config.
func BackupOS(runtimeBin, runtimeName string, prof *config.ResolvedProfile, outputPath string) error {
	absOut, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0755); err != nil {
		return err
	}

	volumeName := config.HomeVolumeName(prof.ContainerName)
	tempDir, err := os.MkdirTemp("", "ws-backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	meta := OSBackupMetadata{
		Version:       "1.0.0",
		BackupTime:    time.Now().UTC(),
		ContainerName: prof.ContainerName,
		VolumeName:    volumeName,
		OS:            prof.OS,
		Arch:          prof.Arch,
		ImageTag:      prof.ImageName,
		GuiMode:       prof.GuiMode,
		HomeMode:      prof.HomeMode,
	}

	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tempDir, "metadata.json"), metaBytes, 0644); err != nil {
		return err
	}

	// Backup home volume if isolated
	if prof.HomeMode == "isolated" {
		homeArchive := filepath.Join(tempDir, "home.tar.gz")
		fmt.Printf("[ws] Backing up persistent home volume (%s)...\n", volumeName)
		var bErr error
		if dir := prof.HomeVolumeDir(); dir != "" {
			bErr = BackupDir(dir, homeArchive)
		} else {
			bErr = BackupVolume(runtimeBin, runtimeName, volumeName, homeArchive)
		}
		if bErr != nil {
			fmt.Printf("[ws] Note: volume backup skipped or empty (%v)\n", bErr)
		}
	}

	// Package temp directory into target tar.gz
	outFile, err := os.Create(absOut)
	if err != nil {
		return err
	}
	defer outFile.Close()

	gw := gzip.NewWriter(outFile)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	return filepath.Walk(tempDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || path == tempDir {
			return err
		}
		rel, _ := filepath.Rel(tempDir, path)
		header, err := tar.FileInfoHeader(info, info.Name())
		if err != nil {
			return err
		}
		header.Name = rel
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
}

// RestoreOS unpacks an OS backup bundle, restores its home volume, and outputs restored profile details.
// prof selects the restore destination: a home_volume directory when the
// profile uses dir mode, otherwise the engine-managed named volume.
func RestoreOS(runtimeBin, runtimeName string, prof *config.ResolvedProfile, inputPath, newContainerName string) (*OSBackupMetadata, error) {
	inFile, err := os.Open(inputPath)
	if err != nil {
		return nil, fmt.Errorf("opening backup %s: %w", inputPath, err)
	}
	defer inFile.Close()

	gr, err := gzip.NewReader(inFile)
	if err != nil {
		return nil, fmt.Errorf("reading gzip: %w", err)
	}
	defer gr.Close()

	tempDir, err := os.MkdirTemp("", "ws-restore-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)

	tr := tar.NewReader(gr)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		target, err := safeArchiveTarget(tempDir, header.Name)
		if err != nil {
			return nil, err
		}
		if header.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(target), 0755)
		f, err := os.Create(target)
		if err != nil {
			return nil, err
		}
		_, _ = io.Copy(f, tr)
		f.Close()
	}

	metaBytes, err := os.ReadFile(filepath.Join(tempDir, "metadata.json"))
	if err != nil {
		return nil, fmt.Errorf("backup metadata.json missing: %w", err)
	}
	var meta OSBackupMetadata
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		return nil, fmt.Errorf("parsing metadata: %w", err)
	}

	targetContainer := meta.ContainerName
	if newContainerName != "" {
		targetContainer = newContainerName
	}
	targetVolume := config.HomeVolumeName(targetContainer)

	homeArchive := filepath.Join(tempDir, "home.tar.gz")
	if _, err := os.Stat(homeArchive); err == nil {
		fmt.Printf("[ws] Restoring home volume %s from backup...\n", targetVolume)
		var rErr error
		if prof != nil && prof.HomeVolume != "" && prof.HomeVolume != config.HomeVolumeEngine {
			rErr = RestoreDir(homeArchive, filepath.Join(prof.HomeVolume, targetVolume))
		} else {
			rErr = RestoreVolume(runtimeBin, runtimeName, targetVolume, homeArchive)
		}
		if rErr != nil {
			return nil, fmt.Errorf("restoring home volume: %w", rErr)
		}
	}

	meta.ContainerName = targetContainer
	meta.VolumeName = targetVolume
	return &meta, nil
}

func createTarGz(srcDir string, w io.Writer) error {
	gw := gzip.NewWriter(w)
	defer gw.Close()
	tw := tar.NewWriter(gw)
	defer tw.Close()

	return filepath.Walk(srcDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil || rel == "." {
			return nil
		}
		header, err := tar.FileInfoHeader(fi, fi.Name())
		if err != nil {
			return err
		}
		header.Name = rel
		if fi.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err == nil {
				header.Linkname = link
			}
		}
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

// safeArchiveTarget resolves a tar header name against the extraction root,
// rejecting anything that would escape it: absolute names, `..` traversal,
// and volume-absolute members. Archives are user-supplied files, so restore
// must never trust member names (beta finding S-1 — restore used to plant
// absolute symlinks and would follow ../.. escapes).
func safeArchiveTarget(root, name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("archive entry escapes the extraction root: %q", name)
	}
	return filepath.Join(root, name), nil
}

// safeSymlinkTarget rejects symlink members whose target is absolute or
// resolves outside the extraction root (linkname is interpreted relative to
// the link's directory).
func safeSymlinkTarget(root, linkPath, linkname string) error {
	if !filepath.IsLocal(linkname) {
		return fmt.Errorf("archive symlink target escapes the extraction root: %q -> %q", linkPath, linkname)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(linkPath), linkname))
	rootClean := filepath.Clean(root)
	if resolved != rootClean && !strings.HasPrefix(resolved, rootClean+string(os.PathSeparator)) {
		return fmt.Errorf("archive symlink target escapes the extraction root: %q -> %q", linkPath, linkname)
	}
	return nil
}

func extractTarGz(r io.Reader, destDir string) error {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gr.Close()
	tr := tar.NewReader(gr)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeArchiveTarget(destDir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR|os.O_TRUNC, header.FileInfo().Mode())
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			f.Close()
		case tar.TypeSymlink:
			if err := safeSymlinkTarget(destDir, target, header.Linkname); err != nil {
				return err
			}
			_ = os.Remove(target)
			_ = os.Symlink(header.Linkname, target)
		}
	}
	return nil
}
