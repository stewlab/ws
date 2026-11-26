package lua

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
	glua "github.com/yuin/gopher-lua"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/runtime"
	"ws/internal/template"
)

func (e *Engine) buildConfigModule() *glua.LTable {
	t := e.L.NewTable()

	e.L.SetField(t, "load", e.L.NewFunction(func(L *glua.LState) int {
		explicit := L.OptString(1, "")
		cfg, err := config.Load(explicit, e.WorkspaceDir)
		if err != nil {
			L.RaiseError("ws.config.load: %v", err)
			return 0
		}
		data, err := toml.Marshal(cfg)
		if err != nil {
			L.RaiseError("ws.config.load marshal: %v", err)
			return 0
		}
		var m map[string]any
		_ = toml.Unmarshal(data, &m)
		m["loaded_path"] = cfg.LoadedPath
		L.Push(ToLuaValue(L, m))
		return 1
	}))

	e.L.SetField(t, "resolve", e.L.NewFunction(func(L *glua.LState) int {
		profName := L.OptString(1, "")
		cfg, err := config.Load("", e.WorkspaceDir)
		if err != nil {
			L.RaiseError("ws.config.resolve: %v", err)
			return 0
		}
		prof, err := cfg.Resolve(profName)
		if err != nil {
			L.RaiseError("ws.config.resolve: %v", err)
			return 0
		}
		if prof.ContainerName == "" {
			prof.ContainerName = config.DefaultContainerName(e.WorkspaceDir)
		}
		if prof.ImageName == "" {
			prof.ImageName = config.DefaultImageName(e.WorkspaceDir)
		}
		L.Push(ToLuaValue(L, map[string]any{
			"name":                  prof.Name,
			"os":                    prof.OS,
			"arch":                  prof.Arch,
			"runtime":               prof.Runtime,
			"gui_mode":              prof.GuiMode,
			"home_mode":             prof.HomeMode,
			"network_mode":          prof.NetworkMode,
			"nested_container_mode": prof.NestedContainerMode,
			"container_name":        prof.ContainerName,
			"image_name":            prof.ImageName,
			"shell":                 prof.Shell,
			"terminal":              prof.Terminal,
			"envs":                  prof.Envs,
		}))
		return 1
	}))

	e.L.SetField(t, "save", e.L.NewFunction(func(L *glua.LState) int {
		tbl := L.CheckTable(1)
		targetPath := L.OptString(2, filepath.Join(e.WorkspaceDir, ".ws", "config.toml"))
		targetPath = config.ResolveFilePath(targetPath, e.WorkspaceDir)
		rawMap := FromLuaValue(tbl)
		data, err := toml.Marshal(rawMap)
		if err != nil {
			L.RaiseError("ws.config.save marshal: %v", err)
			return 0
		}
		cfg := config.DefaultConfig()
		if err := toml.Unmarshal(data, cfg); err != nil {
			L.RaiseError("ws.config.save unmarshal: %v", err)
			return 0
		}
		if err := cfg.Save(targetPath); err != nil {
			L.RaiseError("ws.config.save: %v", err)
			return 0
		}
		L.Push(glua.LString(targetPath))
		return 1
	}))

	return t
}

func (e *Engine) buildRuntimeModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "detect", e.L.NewFunction(func(L *glua.LState) int {
		pref := L.OptString(1, "")
		host, err := runtime.DetectHost(pref)
		if err != nil {
			L.RaiseError("ws.runtime.detect: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, map[string]any{
			"name":        host.RuntimeName,
			"bin":         host.RuntimeBin,
			"uid":         host.UID,
			"gid":         host.GID,
			"username":    host.Username,
			"home":        host.HomeDir,
			"has_dri":     host.HasDRI,
			"has_kvm":     host.HasKVM,
			"has_nvidia":  host.HasNvidiaCDI || host.HasNvidiaDevs,
			"has_wayland": host.HasWayland,
		}))
		return 1
	}))
	return t
}

func (e *Engine) resolveProfileAndHost(profName string) (*config.ResolvedProfile, *runtime.HostInfo, error) {
	cfg, err := config.Load("", e.WorkspaceDir)
	if err != nil {
		return nil, nil, err
	}
	prof, err := cfg.Resolve(profName)
	if err != nil {
		return nil, nil, err
	}
	if prof.ContainerName == "" {
		prof.ContainerName = config.DefaultContainerName(e.WorkspaceDir)
	}
	if prof.ImageName == "" {
		prof.ImageName = config.DefaultImageName(e.WorkspaceDir)
	}
	host, err := runtime.DetectHost(runtime.Preference(prof.Runtime, prof.RuntimeBin))
	if err != nil {
		return nil, nil, err
	}
	return prof, host, nil
}

func (e *Engine) buildContainerModule() *glua.LTable {
	t := e.L.NewTable()

	e.L.SetField(t, "status", e.L.NewFunction(func(L *glua.LState) int {
		profName := L.OptString(1, "")
		prof, host, err := e.resolveProfileAndHost(profName)
		if err != nil {
			L.RaiseError("ws.container.status: %v", err)
			return 0
		}
		st, err := runtime.InspectContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName)
		if err != nil {
			L.RaiseError("ws.container.status: %v", err)
			return 0
		}
		imgExists := runtime.ImageExists(host.RuntimeBin, host.RuntimeName, prof.ImageName)
		L.Push(ToLuaValue(L, map[string]any{
			"name":           prof.ContainerName,
			"image":          prof.ImageName,
			"os":             prof.OS,
			"runtime":        host.RuntimeName,
			"exists":         st.Exists,
			"running":        st.Running,
			"status":         st.Status,
			"image_exists":   imgExists,
			"needs_recreate": st.NeedsRecreate,
		}))
		return 1
	}))

	e.L.SetField(t, "start", e.L.NewFunction(func(L *glua.LState) int {
		prof, host, err := e.resolveProfileAndHost(L.OptString(1, ""))
		if err != nil {
			L.RaiseError("ws.container.start: %v", err)
			return 0
		}
		if err := runtime.StartContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName); err != nil {
			L.RaiseError("ws.container.start: %v", err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))

	e.L.SetField(t, "stop", e.L.NewFunction(func(L *glua.LState) int {
		prof, host, err := e.resolveProfileAndHost(L.OptString(1, ""))
		if err != nil {
			L.RaiseError("ws.container.stop: %v", err)
			return 0
		}
		if err := runtime.StopContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName); err != nil {
			L.RaiseError("ws.container.stop: %v", err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))

	e.L.SetField(t, "clean", e.L.NewFunction(func(L *glua.LState) int {
		prof, host, err := e.resolveProfileAndHost(L.OptString(1, ""))
		if err != nil {
			L.RaiseError("ws.container.clean: %v", err)
			return 0
		}
		keepImage := L.OptBool(2, false)
		_ = runtime.RemoveContainer(host.RuntimeBin, host.RuntimeName, prof.ContainerName, true)
		if !keepImage {
			_ = runtime.RemoveImage(host.RuntimeBin, host.RuntimeName, prof.ImageName, true)
		}
		L.Push(glua.LTrue)
		return 1
	}))

	e.L.SetField(t, "exec", e.L.NewFunction(func(L *glua.LState) int {
		cmdSlice := TableToStringSlice(L.CheckAny(1))
		if len(cmdSlice) == 0 {
			L.ArgError(1, "expected non-empty command table or string")
			return 0
		}
		opts := L.OptTable(2, L.NewTable())
		profName := ""
		if p := opts.RawGetString("profile"); p != glua.LNil {
			profName = p.String()
		}
		workDir := ""
		if wd := opts.RawGetString("workdir"); wd != glua.LNil {
			workDir = wd.String()
		}
		capture := false
		if c := opts.RawGetString("capture"); c == glua.LTrue {
			capture = true
		}
		ignoreError := false
		if ie := opts.RawGetString("ignore_error"); ie == glua.LTrue {
			ignoreError = true
		}
		extraEnv := TableToStringMap(opts.RawGetString("env"))

		if e.Callbacks.ContainerRun != nil {
			code, stdout, stderr, err := e.Callbacks.ContainerRun(e.WorkspaceDir, profName, cmdSlice, extraEnv, workDir, capture)
			if err != nil && !capture && !ignoreError {
				L.RaiseError("container exec failed (exit %d): %v", code, err)
				return 0
			}
			res := L.NewTable()
			res.RawSetString("code", glua.LNumber(code))
			res.RawSetString("stdout", glua.LString(stdout))
			res.RawSetString("stderr", glua.LString(stderr))
			L.Push(res)
			return 1
		}

		prof, host, err := e.resolveProfileAndHost(profName)
		if err != nil {
			L.RaiseError("ws.container.exec: %v", err)
			return 0
		}
		var envList []string
		for k, v := range extraEnv {
			envList = append(envList, fmt.Sprintf("%s=%s", k, v))
		}
		userSpec := fmt.Sprintf("%s:%s", host.UID, host.GID)
		if prof.HomeMode == "none" {
			userSpec = ""
		}
		targetDir := workDir
		if targetDir == "" {
			targetDir = e.WorkspaceDir
		}
		execArgs := runtime.BuildExecArgs(host.RuntimeBin, host.RuntimeName, prof.ContainerName, userSpec, targetDir, !capture, envList, cmdSlice)
		cmd := runtime.RuntimeCmd(host.RuntimeBin, host.RuntimeName, execArgs...)
		var outBuf, errBuf bytes.Buffer
		if capture {
			cmd.Stdout = &outBuf
			cmd.Stderr = &errBuf
		} else {
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
		}
		runErr := cmd.Run()
		code := 0
		if runErr != nil {
			code = 1
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
			if !capture && !ignoreError {
				L.RaiseError("container exec failed: %v", runErr)
				return 0
			}
		}
		res := L.NewTable()
		res.RawSetString("code", glua.LNumber(code))
		res.RawSetString("stdout", glua.LString(outBuf.String()))
		res.RawSetString("stderr", glua.LString(errBuf.String()))
		L.Push(res)
		return 1
	}))

	return t
}

func (e *Engine) buildOSModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "list", e.L.NewFunction(func(L *glua.LState) int {
		oses := osinfo.List()
		out := L.NewTable()
		for i, d := range oses {
			out.RawSetInt(i+1, ToLuaValue(L, map[string]any{
				"id":              d.ID,
				"name":            d.Name,
				"description":     d.Description,
				"base_image":      d.BaseImage,
				"package_manager": d.PackageManager,
				"default_shell":   d.DefaultShell,
			}))
		}
		L.Push(out)
		return 1
	}))
	e.L.SetField(t, "build", e.L.NewFunction(func(L *glua.LState) int {
		prof, host, err := e.resolveProfileAndHost(L.OptString(1, ""))
		if err != nil {
			L.RaiseError("ws.os.build: %v", err)
			return 0
		}
		d, err := osinfo.Get(prof.OS)
		if err != nil {
			L.RaiseError("ws.os.build: %v", err)
			return 0
		}
		cfPath, buildCtx, err := d.ResolveContainerfilePath(prof.Containerfile, e.WorkspaceDir)
		if err != nil {
			L.RaiseError("ws.os.build: %v", err)
			return 0
		}
		if err := runtime.BuildOrPullImage(host.RuntimeBin, host.RuntimeName, cfPath, buildCtx, prof.ImageName, d.BaseImage, runtime.PlatformBuildArgs(host, prof)...); err != nil {
			L.RaiseError("ws.os.build: %v", err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))
	return t
}

func (e *Engine) buildVolumeModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "list", e.L.NewFunction(func(L *glua.LState) int {
		host, err := e.resolveHost()
		if err != nil {
			L.RaiseError("ws.volume.list: %v", err)
			return 0
		}
		vols, err := runtime.ListVolumes(host.RuntimeBin, host.RuntimeName)
		if err != nil {
			L.RaiseError("ws.volume.list: %v", err)
			return 0
		}
		out := L.NewTable()
		for i, v := range vols {
			out.RawSetInt(i+1, ToLuaValue(L, map[string]any{
				"name":       v.Name,
				"driver":     v.Driver,
				"mountpoint": v.Mountpoint,
			}))
		}
		L.Push(out)
		return 1
	}))
	e.L.SetField(t, "backup", e.L.NewFunction(func(L *glua.LState) int {
		name := L.CheckString(1)
		file := config.ResolveFilePath(L.CheckString(2), e.WorkspaceDir)
		host, err := e.resolveHost()
		if err != nil {
			L.RaiseError("ws.volume.backup: %v", err)
			return 0
		}
		if err := runtime.BackupVolume(host.RuntimeBin, host.RuntimeName, name, file); err != nil {
			L.RaiseError("ws.volume.backup: %v", err)
			return 0
		}
		L.Push(glua.LString(file))
		return 1
	}))
	e.L.SetField(t, "restore", e.L.NewFunction(func(L *glua.LState) int {
		name := L.CheckString(1)
		file := config.ResolveFilePath(L.CheckString(2), e.WorkspaceDir)
		host, err := e.resolveHost()
		if err != nil {
			L.RaiseError("ws.volume.restore: %v", err)
			return 0
		}
		if err := runtime.RestoreVolume(host.RuntimeBin, host.RuntimeName, name, file); err != nil {
			L.RaiseError("ws.volume.restore: %v", err)
			return 0
		}
		L.Push(glua.LTrue)
		return 1
	}))
	return t
}

func (e *Engine) buildStorageModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "backup", e.L.NewFunction(func(L *glua.LState) int {
		destDir := config.ResolveFilePath(L.OptString(1, ".ws/backups"), e.WorkspaceDir)
		L.Push(glua.LString(destDir))
		return 1
	}))
	return t
}

func (e *Engine) buildTemplateModule() *glua.LTable {
	t := e.L.NewTable()
	e.L.SetField(t, "list", e.L.NewFunction(func(L *glua.LState) int {
		items, err := template.List()
		if err != nil {
			L.RaiseError("ws.template.list: %v", err)
			return 0
		}
		out := L.NewTable()
		for i, it := range items {
			out.RawSetInt(i+1, ToLuaValue(L, map[string]any{
				"rel_path": it.RelPath,
				"category": it.Category,
				"name":     it.Name,
				"size":     it.Size,
			}))
		}
		L.Push(out)
		return 1
	}))
	e.L.SetField(t, "read", e.L.NewFunction(func(L *glua.LState) int {
		data, err := template.Read(L.CheckString(1))
		if err != nil {
			L.RaiseError("ws.template.read: %v", err)
			return 0
		}
		L.Push(glua.LString(string(data)))
		return 1
	}))
	e.L.SetField(t, "export", e.L.NewFunction(func(L *glua.LState) int {
		cat := L.OptString(1, "all")
		dir := config.ResolveFilePath(L.OptString(2, ".ws/container"), e.WorkspaceDir)
		overwrite := L.OptBool(3, false)
		files, err := template.Export(template.ExportOptions{
			Category:  cat,
			TargetDir: dir,
			Overwrite: overwrite,
		})
		if err != nil {
			L.RaiseError("ws.template.export: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, files))
		return 1
	}))
	return t
}

// resolveHost resolves the workspace profile's configured runtime with full
// context, so Lua bindings honor the config instead of auto-detecting.
func (e *Engine) resolveHost() (*runtime.HostInfo, error) {
	_, host, err := e.resolveProfileAndHost("default")
	if err != nil {
		return nil, err
	}
	return host, nil
}
