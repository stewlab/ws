package osinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ws/internal/template"
)

// OS defines the metadata and build configuration for a supported container OS.
// The capability fields describe what the OS's packages.txt and Containerfile
// actually install — the wizard filters its questions and config validation
// rejects impossible combinations against them.
type OS struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	BaseImage         string   `json:"base_image"`
	PackageManager    string   `json:"package_manager"`
	DefaultShell      string   `json:"default_shell"`
	DefaultTerminal   string   `json:"default_terminal"` // "" = no terminal emulator in the image
	SupportedGuiModes []string `json:"supported_gui_modes"`
	SupportsNested    bool     `json:"supports_nested"`
	SupportedArches   []string `json:"supported_arches"`
	// UpgradeCmd is the [upgrade] argv from the OS definition (os.toml).
	UpgradeCmd []string `json:"-"`
	// Source records the discovery layer: builtin, user, or workspace.
	Source string `json:"-"`
}

// SupportsGuiMode reports whether the image ships a compositor for the mode.
func (d OS) SupportsGuiMode(mode string) bool {
	for _, m := range d.SupportedGuiModes {
		if m == mode {
			return true
		}
	}
	return false
}

// UpgradeCommand returns the non-interactive command slice to upgrade all
// installed OS and software packages inside a running container of this
// distribution, as declared by the OS definition's [upgrade] section.
func (d OS) UpgradeCommand() []string {
	return d.UpgradeCmd
}

// shippedOrder keeps the documented presentation order for the built-in
// set; discovered custom OSes sort after it by id.
var shippedOrder = []string{"arch", "ubuntu", "fedora", "alpine", "freebsd"}

// Get returns the OS definition for the specified id, discovered from
// os.toml definitions (builtin -> ~/.config/ws/os -> .ws/container/os).
func Get(id string) (OS, error) {
	key := strings.ToLower(strings.TrimSpace(id))
	defs, err := DiscoverOSDefs("")
	if err != nil {
		return OS{}, err
	}
	def, ok := defs[key]
	if !ok {
		return OS{}, fmt.Errorf("unknown OS / distribution '%s' (available: %s)", id, strings.Join(OSIDs(defs), ", "))
	}
	return osFromDef(def), nil
}

// List returns all discovered distributions: the shipped set in standard
// order first, then any custom OSes sorted by id.
func List() []OS {
	defs, err := DiscoverOSDefs("")
	if err != nil {
		return nil
	}
	var list []OS
	seen := map[string]bool{}
	for _, id := range shippedOrder {
		if def, ok := defs[id]; ok {
			list = append(list, osFromDef(def))
			seen[id] = true
		}
	}
	var custom []string
	for id := range defs {
		if !seen[id] {
			custom = append(custom, id)
		}
	}
	sort.Strings(custom)
	for _, id := range custom {
		list = append(list, osFromDef(defs[id]))
	}
	return list
}

// osFromDef projects an OSDefinition onto the public OS struct.
func osFromDef(def OSDefinition) OS {
	return OS{
		ID:                def.ID,
		Name:              def.Name,
		Description:       def.Description,
		BaseImage:         def.BaseImage,
		PackageManager:    def.PackageManager,
		DefaultShell:      def.DefaultShell,
		DefaultTerminal:   def.DefaultTerminal,
		SupportedGuiModes: def.GuiModes,
		SupportsNested:    def.SupportsNested,
		SupportedArches:   def.Arches,
		UpgradeCmd:        def.Upgrade.Command,
		Source:            def.Source,
	}
}

// OSIDs lists the discovered OS ids in sorted order.
func OSIDs(defs map[string]OSDefinition) []string {
	ids := make([]string, 0, len(defs))
	for id := range defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// workspaceRecipeCandidates lists the Containerfile locations a workspace
// may carry its own image recipe at, newest spelling first. Shared by the
// resolve/hash/workspace-recipe probes so all three agree on what counts
// as "the workspace owns the recipe".
func workspaceRecipeCandidates(workspaceRoot, osID string) []string {
	return []string{
		filepath.Join(workspaceRoot, ".ws", "container", "os", osID, "Containerfile"),
		filepath.Join(workspaceRoot, ".ws", "container", "distros", osID, "Containerfile"),
		filepath.Join(workspaceRoot, "container", "os", osID, "Containerfile"),
		filepath.Join(workspaceRoot, "container", "distros", osID, "Containerfile"),
		filepath.Join(workspaceRoot, "container", "Containerfile"),
	}
}

// HasWorkspaceRecipe reports whether the workspace carries its own image
// recipe for this OS. Profiles with a packages_file only layer it onto the
// built-in template build; a workspace recipe owns its packages.txt
// outright and must not be clobbered.
func (d OS) HasWorkspaceRecipe(workspaceRoot string) bool {
	if workspaceRoot == "" {
		return false
	}
	for _, c := range workspaceRecipeCandidates(workspaceRoot, d.ID) {
		if _, err := os.Stat(c); err == nil {
			return true
		}
	}
	return false
}

// ResolveContainerfilePath resolves the Containerfile to use:
//  1. If explicitPath is provided (absolute or relative), verifies and returns it.
//  2. Checks the canonical .ws/container/os/<id>/Containerfile.
//  3. Checks the legacy container/<id>/Containerfile spellings, so
//     workspaces predating the .ws layout keep building.
//  4. Checks the legacy path (container/Containerfile).
//  5. If none exists on disk, exports the embedded template to a cached directory and returns it.
func (d OS) ResolveContainerfilePath(explicitPath, workspaceRoot string) (string, string, error) {
	if explicitPath != "" {
		target := explicitPath
		if !filepath.IsAbs(target) {
			if strings.HasPrefix(target, "~/") {
				home, err := os.UserHomeDir()
				if err == nil {
					target = filepath.Join(home, target[2:])
				}
			} else if workspaceRoot != "" {
				target = filepath.Join(workspaceRoot, target)
			}
		}
		if _, err := os.Stat(target); err != nil {
			return "", "", fmt.Errorf("custom Containerfile not found: %s", target)
		}
		return target, filepath.Dir(target), nil
	}

	if workspaceRoot != "" {
		// Canonical layout first (.ws/container/os/<id>/), then the layouts
		// older workspaces may still carry: a top-level container/ and the
		// previous distros/ spelling inside either.
		for _, primary := range workspaceRecipeCandidates(workspaceRoot, d.ID) {
			if _, err := os.Stat(primary); err == nil {
				osDir := filepath.Dir(primary)
				stageCommonFiles(workspaceRoot, osDir)
				return primary, osDir, nil
			}
		}
	}

	// Fall back to embedded template cache
	cacheDir := filepath.Join(os.TempDir(), "ws-templates", d.ID)
	_, err := template.Export(template.ExportOptions{
		TargetDir: cacheDir,
		Category:  d.ID,
		Overwrite: true,
	})
	if err == nil {
		// The embedded tree lays OS images out under images/os/<id> and
		// exports them to os/<id>; older exported caches may still carry
		// the previous distros/ spelling.
		for _, layout := range []string{"os", "distros"} {
			cfPath := filepath.Join(cacheDir, layout, d.ID, "Containerfile")
			if _, err := os.Stat(cfPath); err == nil {
				osDir := filepath.Dir(cfPath)
				stageCommonFiles(workspaceRoot, osDir)
				return cfPath, osDir, nil
			}
		}
	}

	return "", "", fmt.Errorf("unable to resolve Containerfile for OS '%s'", d.ID)
}

// ContainerfileSources returns the Containerfile and packages.txt bytes the
// image for this OS would be built from: the workspace's ejected files when
// present, the embedded templates otherwise. It only reads — nothing is
// staged or exported — so callers can hash the recipe on every run.
func (d OS) ContainerfileSources(explicitPath, workspaceRoot string) (containerfile, packages []byte, ok bool) {
	resolve := func(p string) ([]byte, []byte, bool) {
		cf, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, false
		}
		pkgs, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "packages.txt"))
		return cf, pkgs, true
	}

	if explicitPath != "" {
		target := explicitPath
		if !filepath.IsAbs(target) {
			if strings.HasPrefix(target, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					target = filepath.Join(home, target[2:])
				}
			} else if workspaceRoot != "" {
				target = filepath.Join(workspaceRoot, target)
			}
		}
		return resolve(target)
	}

	if workspaceRoot != "" {
		candidates := []string{
			filepath.Join(workspaceRoot, ".ws", "container", "os", d.ID, "Containerfile"),
			filepath.Join(workspaceRoot, ".ws", "container", "distros", d.ID, "Containerfile"),
			filepath.Join(workspaceRoot, "container", "os", d.ID, "Containerfile"),
			filepath.Join(workspaceRoot, "container", "distros", d.ID, "Containerfile"),
			filepath.Join(workspaceRoot, "container", "Containerfile"),
		}
		for _, primary := range candidates {
			if _, err := os.Stat(primary); err == nil {
				return resolve(primary)
			}
		}
	}

	cf, err := template.Read(filepath.Join("images", "os", d.ID, "Containerfile"))
	if err != nil {
		return nil, nil, false
	}
	pkgs, _ := template.Read(filepath.Join("images", "os", d.ID, "packages.txt"))
	return cf, pkgs, true
}

var commonHelperFiles = []string{
	"entrypoint.sh",
	"ws-cage.sh",
	"ws-clipboard.sh",
	"ws-labwc.conf",
	"ws-labwc.sh",
	"ws-labwc-waybar.css",
	"ws-labwc-waybar.jsonc",
	"ws-sway.conf",
	"ws-sway.sh",
}

func stageCommonFiles(workspaceRoot, targetDir string) {
	for _, f := range commonHelperFiles {
		dst := filepath.Join(targetDir, f)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		// Canonical .ws/container/ first, then the legacy workspace-root
		// container/ directories, then the embedded template.
		for _, src := range []string{
			filepath.Join(workspaceRoot, ".ws", "container", "common", f),
			filepath.Join(workspaceRoot, ".ws", "container", f),
			filepath.Join(workspaceRoot, "container", "common", f),
			filepath.Join(workspaceRoot, "container", f),
		} {
			if data, err := os.ReadFile(src); err == nil {
				perm := os.FileMode(0644)
				if strings.HasSuffix(f, ".sh") {
					perm = 0755
				}
				_ = os.WriteFile(dst, data, perm)
				break
			}
		}
		// Fallback to embedded template
		if _, err := os.Stat(dst); err != nil {
			if data, err := template.Read("common/" + f); err == nil {
				perm := os.FileMode(0644)
				if strings.HasSuffix(f, ".sh") {
					perm = 0755
				}
				_ = os.WriteFile(dst, data, perm)
			}
		}
	}
}
