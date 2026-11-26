package runtimemod

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"ws/internal/template"
)

// layer is one discovery source: a filesystem plus the directory inside it
// that holds runtime module folders, plus the source label to stamp on
// definitions loaded from it.
type layer struct {
	fsys   fs.FS
	dir    string
	source string
}

// systemLayers builds the discovery stack in ascending precedence:
// builtin (embedded templates) → user (~/.config/ws) → workspace (.ws).
func systemLayers(wsRoot string) []layer {
	var layers []layer

	// 1. Builtin embedded modules; fall back to the repo templates directory
	// when running from a source checkout without the embedded FS.
	if template.TemplateFS != nil {
		layers = append(layers, layer{fsys: template.TemplateFS, dir: "templates/runtimes", source: "builtin"})
	} else {
		for _, rel := range []string{filepath.Join("..", "..", "templates", "runtimes"), filepath.Join("templates", "runtimes")} {
			if st, err := os.Stat(rel); err == nil && st.IsDir() {
				layers = append(layers, layer{fsys: os.DirFS(rel), dir: ".", source: "builtin"})
				break
			}
		}
	}

	// 2. User-global modules.
	if ud := userDir(); ud != "" {
		layers = append(layers, layer{fsys: os.DirFS(ud), dir: ".", source: "user"})
	}

	// 3. Workspace-local modules.
	if wsRoot != "" {
		layers = append(layers, layer{fsys: os.DirFS(filepath.Join(wsRoot, ".ws")), dir: "runtimes", source: "workspace"})
	}

	return layers
}

// Discover loads all runtime module definitions in precedence order. A later
// layer with the same id overrides an earlier one. Errors name the offending
// file; a broken definition in one layer fails discovery (callers surface
// the path so the user can fix or remove it).
func Discover(wsRoot string) (map[string]Definition, error) {
	return discoverFrom(systemLayers(wsRoot))
}

// discoverFrom applies the layer stack; it is the testable core of Discover.
func discoverFrom(layers []layer) (map[string]Definition, error) {
	defs := make(map[string]Definition)
	for _, ln := range layers {
		if ln.fsys == nil || ln.dir == "" {
			continue
		}
		entries, err := fs.ReadDir(ln.fsys, ln.dir)
		if err != nil {
			// A missing layer directory is normal (no user modules, plain
			// workspace); only report real read failures.
			if !os.IsNotExist(err) && ln.source != "user" && ln.source != "workspace" {
				return nil, fmt.Errorf("reading %s runtime modules: %w", ln.source, err)
			}
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			path := ln.dir + "/" + e.Name() + "/" + definitionFile
			if ln.dir == "." {
				path = e.Name() + "/" + definitionFile
			}
			data, err := fs.ReadFile(ln.fsys, path)
			if err != nil {
				continue // directory without a definition file
			}
			d, err := Parse(data, e.Name())
			if err != nil {
				return nil, fmt.Errorf("%s: %w", sourcePath(ln.source, e.Name(), definitionFile), err)
			}
			d.Source = ln.source
			defs[d.ID] = d
		}
	}
	return defs, nil
}

// sourcePath renders a human-facing location for error messages.
func sourcePath(source, id, file string) string {
	switch source {
	case "builtin":
		return "templates/runtimes/" + id + "/" + file
	case "user":
		return "~/.config/ws/runtimes/" + id + "/" + file
	default:
		return ".ws/runtimes/" + id + "/" + file
	}
}

// List returns all discovered definitions sorted by id.
func List(wsRoot string) ([]Definition, error) {
	defs, err := Discover(wsRoot)
	if err != nil {
		return nil, err
	}
	out := make([]Definition, 0, len(defs))
	for _, id := range SortedIDs(defs) {
		out = append(out, defs[id])
	}
	return out, nil
}
