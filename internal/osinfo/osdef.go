package osinfo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/pelletier/go-toml/v2"

	"ws/internal/template"
)

// OSDefinition is a declarative OS module: an os.toml that sits next to the
// OS's Containerfile and packages.txt. Parse and discovery land here first
// (W1); Get/List switch from the hard-coded Go registry to these
// definitions in W4.
//
// Discovery precedence mirrors runtimes and service modules:
//  1. builtin: templates/images/os/<id>/os.toml (embedded FS)
//  2. user:    ~/.config/ws/os/<id>/os.toml
//  3. workspace: .ws/container/os/<id>/os.toml (the existing eject target)
type OSDefinition struct {
	ID              string   `toml:"id" json:"id"`
	Name            string   `toml:"name" json:"name"`
	Description     string   `toml:"description" json:"description"`
	BaseImage       string   `toml:"base_image" json:"base_image"`
	PackageManager  string   `toml:"package_manager" json:"package_manager"`
	DefaultShell    string   `toml:"default_shell" json:"default_shell"`
	DefaultTerminal string   `toml:"default_terminal" json:"default_terminal"`
	GuiModes        []string `toml:"gui_modes,omitempty" json:"gui_modes,omitempty"`
	SupportsNested  bool     `toml:"supports_nested" json:"supports_nested"`
	Arches          []string `toml:"arches,omitempty" json:"arches,omitempty"`

	Install CommandSet  `toml:"install" json:"install"`
	Upgrade CommandSet  `toml:"upgrade" json:"upgrade"`
	Clean   *CommandSet `toml:"clean,omitempty" json:"clean,omitempty"`

	Source   string   `toml:"-" json:"source"`
	DirName  string   `toml:"-" json:"-"`
	Warnings []string `toml:"-" json:"warnings,omitempty"`
}

// CommandSet is an argv command (never a shell string) with optional env.
type CommandSet struct {
	Command []string          `toml:"command" json:"command"`
	Env     map[string]string `toml:"env,omitempty" json:"env,omitempty"`
}

// knownGuiModes is the accepted gui_modes vocabulary, matching the config
// validation set.
var knownGuiModes = map[string]bool{
	"none": true, "sway": true, "labwc": true, "cage": true,
	"direct": true, "x11": true,
}

// knownTopLevel for os.toml; unknown keys warn for forward compatibility.
var knownTopLevel = map[string]bool{
	"id": true, "name": true, "description": true, "base_image": true,
	"package_manager": true, "default_shell": true, "default_terminal": true,
	"gui_modes": true, "supports_nested": true, "arches": true,
	"install": true, "upgrade": true, "clean": true,
}

// definitionFile is the file name inside each OS module directory.
const osDefFile = "os.toml"

// ParseOSDef reads an os.toml payload. dirName is the directory the payload
// was loaded from; ID must equal it.
func ParseOSDef(data []byte, dirName string) (OSDefinition, error) {
	var d OSDefinition
	if err := toml.Unmarshal(data, &d); err != nil {
		return d, fmt.Errorf("OS definition %q: %w", dirName, err)
	}
	d.DirName = dirName

	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err == nil {
		for k := range raw {
			if !knownTopLevel[k] {
				d.Warnings = append(d.Warnings,
					fmt.Sprintf("OS definition %q: unknown top-level key %q (written by a newer ws?)", dirName, k))
			}
		}
	}

	if d.Name == "" {
		d.Name = d.ID
	}
	if err := d.Validate(); err != nil {
		return d, err
	}
	return d, nil
}

// Validate enforces the os.toml structural contract.
func (d OSDefinition) Validate() error {
	if d.ID == "" {
		return fmt.Errorf("OS definition %q: id is required", d.DirName)
	}
	if d.DirName != "" && d.ID != d.DirName {
		return fmt.Errorf("OS definition %q: id %q must match its directory name", d.DirName, d.ID)
	}
	if d.BaseImage == "" {
		return fmt.Errorf("OS module %q: base_image is required", d.ID)
	}
	if d.PackageManager == "" {
		return fmt.Errorf("OS module %q: package_manager is required", d.ID)
	}
	if len(d.Install.Command) == 0 {
		return fmt.Errorf("OS module %q: [install] command is required (argv array)", d.ID)
	}
	if len(d.Upgrade.Command) == 0 {
		return fmt.Errorf("OS module %q: [upgrade] command is required (argv array)", d.ID)
	}
	for _, g := range d.GuiModes {
		if !knownGuiModes[g] {
			return fmt.Errorf("OS module %q: invalid gui_mode %q (allowed: none, sway, labwc, cage, direct, x11)", d.ID, g)
		}
	}
	return nil
}

// osLayer is one OS discovery source.
type osLayer struct {
	fsys   fs.FS
	dir    string
	source string
}

// osSystemLayers builds the OS discovery stack in ascending precedence.
func osSystemLayers(wsRoot string) []osLayer {
	var layers []osLayer
	if template.TemplateFS != nil {
		layers = append(layers, osLayer{fsys: template.TemplateFS, dir: "templates/images/os", source: "builtin"})
	} else {
		for _, rel := range []string{filepath.Join("..", "..", "templates", "images", "os"), filepath.Join("templates", "images", "os")} {
			if st, err := os.Stat(rel); err == nil && st.IsDir() {
				layers = append(layers, osLayer{fsys: os.DirFS(rel), dir: ".", source: "builtin"})
				break
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		layers = append(layers, osLayer{fsys: os.DirFS(filepath.Join(home, ".config", "ws")), dir: "os", source: "user"})
	}
	if wsRoot != "" {
		layers = append(layers, osLayer{fsys: os.DirFS(filepath.Join(wsRoot, ".ws", "container")), dir: "os", source: "workspace"})
	}
	return layers
}

// DiscoverOSDefs loads all OS definitions in precedence order; a later layer
// with the same id overrides an earlier one.
func DiscoverOSDefs(wsRoot string) (map[string]OSDefinition, error) {
	return discoverOSFrom(osSystemLayers(wsRoot))
}

// discoverOSFrom applies the layer stack; it is the testable core.
func discoverOSFrom(layers []osLayer) (map[string]OSDefinition, error) {
	defs := make(map[string]OSDefinition)
	for _, ln := range layers {
		if ln.fsys == nil || ln.dir == "" {
			continue
		}
		entries, err := fs.ReadDir(ln.fsys, ln.dir)
		if err != nil {
			if !os.IsNotExist(err) && ln.source != "user" && ln.source != "workspace" {
				return nil, fmt.Errorf("reading %s OS definitions: %w", ln.source, err)
			}
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			path := ln.dir + "/" + e.Name() + "/" + osDefFile
			if ln.dir == "." {
				path = e.Name() + "/" + osDefFile
			}
			data, err := fs.ReadFile(ln.fsys, path)
			if err != nil {
				continue // directory without a definition file
			}
			d, err := ParseOSDef(data, e.Name())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", osSourcePath(ln.source, e.Name()), err)
			}
			d.Source = ln.source
			defs[d.ID] = d
		}
	}
	return defs, nil
}

// osSourcePath renders a human-facing location for error messages.
func osSourcePath(source, id string) string {
	switch source {
	case "builtin":
		return "templates/images/os/" + id + "/" + osDefFile
	case "user":
		return "~/.config/ws/os/" + id + "/" + osDefFile
	default:
		return ".ws/container/os/" + id + "/" + osDefFile
	}
}

// ListOSDefs returns all discovered OS definitions sorted by id.
func ListOSDefs(wsRoot string) ([]OSDefinition, error) {
	defs, err := DiscoverOSDefs(wsRoot)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(defs))
	for id := range defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]OSDefinition, 0, len(ids))
	for _, id := range ids {
		out = append(out, defs[id])
	}
	return out, nil
}
