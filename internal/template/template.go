package template

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// TemplateFS holds the embedded templates filesystem passed from main.
var TemplateFS fs.FS

// SetFS initializes the embedded template filesystem. Accepts any
// filesystem implementation; main passes the compiled-in embed.FS and
// tests may pass a fstest.MapFS.
func SetFS(f fs.FS) {
	TemplateFS = f
}

// TemplateInfo describes an embedded template file.
type TemplateInfo struct {
	RelPath  string `json:"rel_path"`
	Category string `json:"category"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
}

// List returns a list of all embedded templates.
func List() ([]TemplateInfo, error) {
	if TemplateFS == nil {
		return nil, fmt.Errorf("template filesystem not initialized")
	}
	var list []TemplateInfo

	err := fs.WalkDir(TemplateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		rel := strings.TrimPrefix(path, "templates/")
		category := "root"
		parts := strings.Split(rel, "/")
		if len(parts) > 1 {
			category = parts[0]
			if category == "images" && len(parts) > 3 {
				// images/<group>/<name>/ — e.g. images/os/arch,
				// images/kvm/backup-tools.
				category = "images/" + parts[1] + "/" + parts[2]
			} else if (category == "os" || category == "profiles" || category == "runtimes" || category == "images") && len(parts) > 2 {
				category = category + "/" + parts[1]
			}
		}

		list = append(list, TemplateInfo{
			RelPath:  rel,
			Category: category,
			Name:     filepath.Base(path),
			Size:     info.Size(),
		})
		return nil
	})

	return list, err
}

// Read returns the raw content of an embedded template by its relative path.
func Read(relPath string) ([]byte, error) {
	if TemplateFS == nil {
		return nil, fs.ErrNotExist
	}
	relPath = strings.TrimPrefix(relPath, "/")
	fullPath := relPath
	if !strings.HasPrefix(fullPath, "templates/") {
		fullPath = "templates/" + relPath
	}
	return fs.ReadFile(TemplateFS, fullPath)
}

// Files lists the regular files directly inside relDir of the template
// tree (subdirectories are not followed). Profile templates carry
// companion files — package lists for packages_file, Lua helpers — that
// `ws init` copies next to config.toml so a template works out of the box.
func Files(relDir string) ([]string, error) {
	if TemplateFS == nil {
		return nil, fs.ErrNotExist
	}
	relDir = strings.TrimPrefix(relDir, "/")
	fullPath := relDir
	if !strings.HasPrefix(fullPath, "templates/") {
		fullPath = "templates/" + relDir
	}
	entries, err := fs.ReadDir(TemplateFS, fullPath)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// ExportOptions controls export behavior.
type ExportOptions struct {
	TargetDir string
	Category  string // "all", "config", "common", "os", "kvm", "images", an OS id ("arch"), a profile name, or a KVM image name ("backup-tools")
	Overwrite bool
}

// profilePrefix returns the directory prefix of a profile-template category:
// profiles/<name>/. Profiles are addressed by their own directory name, so
// `ws template export <name>` works for every shipped profile template
// without a per-name branch.
func profilePrefix(category string) string {
	return "profiles/" + strings.ToLower(category) + "/"
}

// osPrefix returns the directory prefix of an OS-image category:
// images/os/<id>/. OS images are addressed by their own directory name, so
// `ws template export <id>` works for every shipped OS image without a
// per-name branch.
func osPrefix(category string) string {
	return "images/os/" + strings.ToLower(category) + "/"
}

// imagePrefix returns the directory prefix of a KVM image-template category:
// images/kvm/<name>/. KVM images are addressed by their own directory name, so
// `ws template export <name>` works for every shipped KVM image without a
// per-name branch.
func imagePrefix(category string) string {
	return "images/kvm/" + strings.ToLower(category) + "/"
}

// Export copies embedded template files to the target directory.
func Export(opts ExportOptions) ([]string, error) {
	if opts.TargetDir == "" {
		opts.TargetDir = ".ws/container"
	}

	targetDir, err := filepath.Abs(opts.TargetDir)
	if err != nil {
		return nil, fmt.Errorf("resolving target directory: %w", err)
	}

	var exported []string
	category := strings.ToLower(strings.TrimSpace(opts.Category))
	if category == "" {
		category = "all"
	}

	if TemplateFS == nil {
		return nil, fmt.Errorf("template filesystem not initialized")
	}

	err = fs.WalkDir(TemplateFS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		rel := strings.TrimPrefix(path, "templates/")

		// Check filter
		if category != "all" {
			match := false
			switch category {
			case "config":
				if rel == "config.toml" {
					match = true
				}
			case "common":
				if strings.HasPrefix(rel, "common/") {
					match = true
				}
			case "os":
				if strings.HasPrefix(rel, "images/os/") {
					match = true
				}
			case "kvm":
				if strings.HasPrefix(rel, "images/kvm/") {
					match = true
				}
			case "images":
				if strings.HasPrefix(rel, "images/") {
					match = true
				}
			case "runtimes":
				if strings.HasPrefix(rel, "runtimes/") {
					match = true
				}
			case "arch", "ubuntu", "fedora", "alpine", "freebsd":
				if strings.HasPrefix(rel, osPrefix(category)) || strings.HasPrefix(rel, "common/") {
					match = true
				}
			}
			// Every profile and KVM image directory is its own category —
			// "server", "native", "desktop", "backup-tools", … — so
			// shipping a new one needs no branch here.
			if !match && (strings.HasPrefix(rel, profilePrefix(category)) || strings.HasPrefix(rel, imagePrefix(category))) {
				match = true
			}
			if !match {
				return nil
			}
		}

		destPath := filepath.Join(targetDir, rel)
		switch {
		case category == "all" || category == "images":
			// Keep the embedded tree intact.
		case strings.HasPrefix(rel, profilePrefix(category)):
			destPath = filepath.Join(targetDir, strings.TrimPrefix(rel, profilePrefix(category)))
		case strings.HasPrefix(rel, imagePrefix(category)):
			// A named KVM image (backup-tools) ejects to its build context root.
			destPath = filepath.Join(targetDir, strings.TrimPrefix(rel, imagePrefix(category)))
		case strings.HasPrefix(rel, "images/"):
			// OS images eject to os/<id>/ (the canonical .ws/container
			// layout); KVM images eject to kvm/<name>/.
			destPath = filepath.Join(targetDir, strings.TrimPrefix(rel, "images/"))
		case category == "config" && rel == "config.toml":
			// If exporting only config, write directly to target file or target dir
			if strings.HasSuffix(opts.TargetDir, ".toml") {
				destPath = targetDir
			} else {
				destPath = filepath.Join(targetDir, "config.toml")
			}
		}

		destDir := filepath.Dir(destPath)
		if err := os.MkdirAll(destDir, 0755); err != nil {
			return fmt.Errorf("creating directory %s: %w", destDir, err)
		}

		if _, err := os.Stat(destPath); err == nil && !opts.Overwrite {
			// Skip existing file without overwrite
			return nil
		}

		data, err := fs.ReadFile(TemplateFS, path)
		if err != nil {
			return fmt.Errorf("reading embedded template %s: %w", path, err)
		}

		perm := os.FileMode(0644)
		if strings.HasSuffix(destPath, ".sh") {
			perm = 0755
		}

		if err := os.WriteFile(destPath, data, perm); err != nil {
			return fmt.Errorf("writing file %s: %w", destPath, err)
		}

		exported = append(exported, destPath)

		// For OS exports, also mirror common helper files into os/<os>/
		// so Containerfile COPY commands succeed when build context is os/<os>/
		if strings.HasPrefix(rel, "common/") && (category == "arch" || category == "ubuntu" || category == "fedora" || category == "alpine" || category == "freebsd") {
			distroDest := filepath.Join(targetDir, "os", category, filepath.Base(rel))
			// The OS directory is created later in the walk (common/ sorts
			// before os/), so the mirror needs its own MkdirAll.
			if err := os.MkdirAll(filepath.Dir(distroDest), 0755); err == nil {
				if err := os.WriteFile(distroDest, data, perm); err == nil {
					exported = append(exported, distroDest)
				}
			}
		}
		return nil
	})

	return exported, err
}
