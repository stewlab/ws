package runtimemod

import (
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// The runtime package resolves engine capabilities by module id, often
// holding only the id string (e.g. BuildExecArgs receives the name). The
// registry caches definitions so those lookups never re-read the filesystem
// per call: Resolve() Remember()s what it discovered (including workspace
// modules), and Lookup falls back to the builtin+user layers.

var (
	cacheMu sync.RWMutex
	cache   = map[string]Definition{}
)

// Remember caches a discovered definition for later Lookup by id.
func Remember(d Definition) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cache[d.ID] = d
}

// Lookup returns the definition for a runtime module id, consulting the
// remember-cache first, then the builtin and user layers. The workspace
// layer is only consulted by Discover(wsRoot)/Resolve; a workspace module
// reaches Lookup because Resolve Remember()ed it.
func Lookup(id string) (Definition, bool) {
	cacheMu.RLock()
	d, ok := cache[id]
	cacheMu.RUnlock()
	if ok {
		return d, true
	}
	defs, err := Discover("")
	if err == nil {
		cacheMu.Lock()
		for _, def := range defs {
			if _, seen := cache[def.ID]; !seen {
				cache[def.ID] = def
			}
		}
		cacheMu.Unlock()
		d, ok = defs[id]
	}
	return d, ok
}

// KnownIDs lists every discoverable module id, sorted.
func KnownIDs() []string {
	defs, err := Discover("")
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(defs))
	for id := range defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// legacySyntheticName is the runtime id reported for unknown custom
// binaries: the historical docker-compatible default. The synthetic
// definition carries the same capabilities as the docker module.
const legacySyntheticName = "docker"

// SyntheticDocker returns the docker-dialect definition applied to custom
// binaries whose engine could not be identified (the documented legacy
// fallback). The binary path rides along for diagnostics only.
func SyntheticDocker(bin string) Definition {
	d, ok := Lookup(legacySyntheticName)
	if !ok {
		// Without even the builtin docker module, refuse to guess flags.
		return Definition{ID: legacySyntheticName, Name: legacySyntheticName, DirName: legacySyntheticName}
	}
	d.Binaries = []string{bin}
	return d
}

// sniffVersion runs the version probe argv against bin and reports whether
// the module's version regex matches the output.
func (d Definition) sniffVersion(bin string) bool {
	if len(d.Version.Args) == 0 || d.Version.Regex == "" {
		return false
	}
	re, err := regexp.Compile(d.Version.Regex)
	if err != nil {
		return false
	}
	out, err := exec.Command(bin, d.Version.Args...).CombinedOutput()
	if err != nil && len(out) == 0 {
		return false
	}
	return re.MatchString(string(out))
}

// SniffBinary identifies which discovered module a binary belongs to by
// running its version probe. Empty result means "unidentified": callers
// apply the docker-dialect synthetic definition.
func SniffBinary(bin string) string {
	defs, err := Discover("")
	if err != nil {
		return ""
	}
	ids := SortedIDs(defs)
	// Name-based match first (podman-style binaries advertise themselves in
	// their filename), then version probes in id order for determinism.
	base := strings.ToLower(filepathBase(bin))
	for _, id := range ids {
		if base == id || strings.HasPrefix(base, id) {
			return id
		}
	}
	for _, id := range ids {
		if defs[id].sniffVersion(bin) {
			return id
		}
	}
	// The native engine has no module definition; wrappers around it
	// advertise "spod" in their version output.
	if out, err := exec.Command(bin, "--version").CombinedOutput(); err == nil {
		if strings.Contains(strings.ToLower(string(out)), "spod") {
			return "spod"
		}
	}
	return ""
}

// Effective returns the capability flags for a GOOS: the base flags with any
// [capabilities.<goos>] overrides applied.
func (c CapabilitySet) Effective(goos string) CapabilitySet {
	out := CapabilitySet{Flags: make(map[string]bool, len(c.Flags)), KeepIDFallback: c.KeepIDFallback}
	for k, v := range c.Flags {
		out.Flags[k] = v
	}
	if over, ok := c.Platform[goos]; ok {
		for k, v := range over {
			out.Flags[k] = v
		}
	}
	return out
}

// Bool reports whether the named capability is enabled in this set.
func (c CapabilitySet) Bool(name string) bool { return c.Flags[name] }

// platformSubRe matches [capabilities.<goos>] sub-table keys during the raw
// parse pass.
var platformSubRe = func() *regexp.Regexp {
	names := make([]string, 0, len(knownPlatforms))
	for p := range knownPlatforms {
		names = append(names, p)
	}
	sort.Strings(names)
	return regexp.MustCompile(`^(` + strings.Join(names, "|") + `)$`)
}()

// extendParseCapabilities teaches parseCapabilitySet about platform
// sub-tables: [capabilities.darwin] overrides flags for that GOOS.
func extendParseCapabilities(dirName string, caps map[string]any, out *CapabilitySet) error {
	for name, val := range caps {
		if name == "keep_id_fallback" {
			s, ok := val.(string)
			if !ok {
				return fmt.Errorf("runtime module %q: capabilities.keep_id_fallback must be a string", dirName)
			}
			out.KeepIDFallback = s
			continue
		}
		if platformSubRe.MatchString(name) {
			sub, ok := val.(map[string]any)
			if !ok {
				return fmt.Errorf("runtime module %q: [capabilities.%s] must be a table", dirName, name)
			}
			flags := make(map[string]bool, len(sub))
			for flag, raw := range sub {
				b, ok := raw.(bool)
				if !ok {
					return fmt.Errorf("runtime module %q: capabilities.%s.%s must be a boolean (got %T)", dirName, name, flag, raw)
				}
				flags[flag] = b
			}
			if out.Platform == nil {
				out.Platform = map[string]map[string]bool{}
			}
			out.Platform[name] = flags
			continue
		}
		b, ok := val.(bool)
		if !ok {
			return fmt.Errorf("runtime module %q: capability %q must be a boolean (got %T)", dirName, name, val)
		}
		if out.Flags == nil {
			out.Flags = make(map[string]bool)
		}
		out.Flags[name] = b
	}
	return nil
}

// filepathBase is filepath.Base without importing path/filepath here too.
func filepathBase(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// lookPathOnPATH reports whether bin resolves on PATH.
func lookPathOnPATH(bin string) (string, bool) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", false
	}
	return path, true
}

// resolveBinaryFor tries each of the module's binary candidates.
func resolveBinaryFor(d Definition) (string, bool) {
	for _, bin := range d.Binaries {
		if p, ok := lookPathOnPATH(bin); ok {
			return p, true
		}
	}
	return "", false
}

// ResolveBinaryPath returns the first binaries[] candidate found on PATH.
func ResolveBinaryPath(d Definition) (string, bool) {
	return resolveBinaryFor(d)
}

// argTokenRe matches {placeholder} tokens in argv fragments.
var argTokenRe = regexp.MustCompile(`\{([a-z_][a-z_0-9]*)\}`)

// ExpandArgs substitutes {placeholder} tokens with params. Unknown
// placeholders are left as-is: validation catches typos at load time, and
// leaving them visible makes an unset parameter obvious in errors.
func ExpandArgs(argv []string, params map[string]string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = argTokenRe.ReplaceAllStringFunc(a, func(m string) string {
			name := m[1 : len(m)-1]
			if v, ok := params[name]; ok {
				return v
			}
			return m
		})
	}
	return out
}

// SortedByPriority returns definitions ordered by auto_priority (ties by
// id): the canonical probe and iteration order.
func SortedByPriority(defs map[string]Definition) []Definition {
	type entry struct {
		id  string
		def Definition
	}
	entries := make([]entry, 0, len(defs))
	for id, def := range defs {
		entries = append(entries, entry{id, def})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].def.AutoPriority != entries[j].def.AutoPriority {
			return entries[i].def.AutoPriority < entries[j].def.AutoPriority
		}
		return entries[i].id < entries[j].id
	})
	out := make([]Definition, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.def)
	}
	return out
}

// EffectiveCapabilities resolves the definition's capability set for a GOOS.
func (d Definition) EffectiveCapabilities(goos string) CapabilitySet {
	return d.Capabilities.Effective(goos)
}
