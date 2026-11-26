package runtimemod

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// requiredFragment maps a capability flag to the [args] fragment a module
// must ship when the capability is true. The mapping is data so new
// capabilities can be added without touching call sites.
var requiredFragment = map[string]string{
	"keep_id":           "userns_keep_id",
	"user_override":     "user",
	"label_disable":     "security_label_disable",
	"nested_unmask":     "security_unmask_all",
	"no_new_privileges": "security_no_new_privileges",
	"seccomp_profile":   "seccomp",
	"cgroup_pids":       "pids_limit",
	"shm_size":          "shm_size",
	"init_process":      "init",
	"port_publish":      "publish",
	"add_host_gateway":  "extra_host",
	"arch_select":       "arch",
}

// knownOps are the standalone [ops] operation names ws understands. Unknown
// keys are a load error: unlike [args] fragments (forward compatible), an
// unrecognized operation name means the module cannot drive that operation
// and would fail confusingly at run time.
var knownOps = map[string]bool{
	"inspect_container": true, "image_exists": true, "image_build": true,
	"image_rm": true, "container_start": true, "container_stop": true,
	"container_rm": true, "container_rename": true, "container_logs": true,
	"container_exec": true, "volume_ls": true, "volume_rm": true,
	"image_save_oci": true, "image_load": true,
}

// knownPlaceholders is the {placeholder} registry accepted inside [args],
// [ops], and keep_id_fallback fragments. Placeholders are expanded by the
// run/build paths (W2); an unknown one is a typo and fails at load.
var knownPlaceholders = map[string]bool{
	"name": true, "hostname": true, "k": true, "v": true, "n": true,
	"size": true, "network": true, "bind": true, "host_port": true,
	"container_port": true, "ip": true, "src": true, "dst": true,
	"opts": true, "dev": true, "uid": true, "gid": true, "tag": true,
	"file": true, "context": true, "ref": true, "tail": true, "old": true,
	"new": true, "timeout": true, "arch": true, "platform": true,
	"path": true, "cmd": true,
}

// placeholderRe matches single-brace placeholders like {name}. Double-brace
// Go template text (e.g. {{.State.Status}} in inspect formats) does not
// match, because its content contains characters outside [a-z0-9_].
var placeholderRe = regexp.MustCompile(`\{([a-z_][a-z_0-9]*)\}`)

// Validate enforces the structural contract of a runtime definition.
// Errors name the offending field; warnings are already collected in
// Definition.Warnings by Parse.
func (d Definition) Validate() error {
	if d.ID == "" {
		return fmt.Errorf("runtime definition %q: id is required", d.DirName)
	}
	if d.DirName != "" && d.ID != d.DirName {
		return fmt.Errorf("runtime definition %q: id %q must match its directory name", d.DirName, d.ID)
	}
	for _, p := range d.Platforms {
		if !knownPlatforms[p] {
			return fmt.Errorf("runtime module %q: invalid platform %q (allowed: linux, darwin, windows, freebsd, openbsd, netbsd)", d.ID, p)
		}
	}
	if d.AutoPriority < 0 {
		return fmt.Errorf("runtime module %q: auto_priority must be >= 0", d.ID)
	}

	// Every enabled capability must have its required fragment present.
	var caps []string
	for cap := range d.Capabilities.Flags {
		caps = append(caps, cap)
	}
	sort.Strings(caps)
	for _, cap := range caps {
		if !d.Capabilities.Flags[cap] {
			continue
		}
		frag, ok := requiredFragment[cap]
		if !ok {
			continue // capability without a fragment requirement
		}
		if _, ok := d.Args[frag]; !ok {
			return fmt.Errorf("runtime module %q: capability %q is enabled but the required [args] fragment %q is missing", d.ID, cap, frag)
		}
	}

	// Operation names must be known; fragments must use known placeholders.
	var opKeys []string
	for op := range d.Ops {
		opKeys = append(opKeys, op)
	}
	sort.Strings(opKeys)
	for _, op := range opKeys {
		if !knownOps[op] {
			return fmt.Errorf("runtime module %q: unknown [ops] key %q (known: %s)", d.ID, op, strings.Join(sortedKeys(knownOps), ", "))
		}
		if err := checkPlaceholders(d.ID, "ops."+op, d.Ops[op]); err != nil {
			return err
		}
	}
	var argKeys []string
	for k := range d.Args {
		argKeys = append(argKeys, k)
	}
	sort.Strings(argKeys)
	for _, k := range argKeys {
		if err := checkPlaceholders(d.ID, "args."+k, d.Args[k]); err != nil {
			return err
		}
	}
	if d.Capabilities.KeepIDFallback != "" {
		if err := checkPlaceholders(d.ID, "capabilities.keep_id_fallback", []string{d.Capabilities.KeepIDFallback}); err != nil {
			return err
		}
	}
	return nil
}

// checkPlaceholders verifies every {placeholder} in the fragment is known.
func checkPlaceholders(id, where string, argv []string) error {
	for _, arg := range argv {
		for _, m := range placeholderRe.FindAllStringSubmatch(arg, -1) {
			if !knownPlaceholders[m[1]] {
				return fmt.Errorf("runtime module %q: unknown placeholder {%s} in %s", id, m[1], where)
			}
		}
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
