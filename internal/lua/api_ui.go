package lua

import (
	"os"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	glua "github.com/yuin/gopher-lua"
	"golang.org/x/term"
)

func isInteractiveTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func parseHuhOptions(tbl *glua.LTable) []huh.Option[string] {
	var opts []huh.Option[string]
	if tbl == nil {
		return opts
	}
	maxN := tbl.MaxN()
	for i := 1; i <= maxN; i++ {
		item := tbl.RawGetInt(i)
		switch v := item.(type) {
		case glua.LString:
			s := string(v)
			opts = append(opts, huh.NewOption(s, s))
		case *glua.LTable:
			label := v.RawGetString("label").String()
			val := v.RawGetString("value").String()
			if label == "nil" || label == "" {
				label = val
			}
			opts = append(opts, huh.NewOption(label, val))
		}
	}
	return opts
}

func (e *Engine) buildUIModule() *glua.LTable {
	t := e.L.NewTable()

	e.L.SetField(t, "select", e.L.NewFunction(func(L *glua.LState) int {
		spec := L.CheckTable(1)
		title := spec.RawGetString("title").String()
		desc := spec.RawGetString("description").String()
		if desc == "nil" {
			desc = ""
		}
		defVal := spec.RawGetString("default").String()
		if defVal == "nil" {
			defVal = ""
		}
		optTbl, _ := spec.RawGetString("options").(*glua.LTable)
		opts := parseHuhOptions(optTbl)
		choice := defVal
		if choice == "" && len(opts) > 0 {
			choice = opts[0].Value
		}

		if !isInteractiveTTY() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
			L.Push(glua.LString(choice))
			return 1
		}

		sel := huh.NewSelect[string]().
			Title(title).
			Description(desc).
			Options(opts...).
			Value(&choice)
		if err := huh.NewForm(huh.NewGroup(sel)).Run(); err != nil {
			L.RaiseError("ws.ui.select: %v", err)
			return 0
		}
		L.Push(glua.LString(choice))
		return 1
	}))

	e.L.SetField(t, "multiselect", e.L.NewFunction(func(L *glua.LState) int {
		spec := L.CheckTable(1)
		title := spec.RawGetString("title").String()
		desc := spec.RawGetString("description").String()
		if desc == "nil" {
			desc = ""
		}
		optTbl, _ := spec.RawGetString("options").(*glua.LTable)
		opts := parseHuhOptions(optTbl)
		choices := TableToStringSlice(spec.RawGetString("defaults"))

		if !isInteractiveTTY() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
			L.Push(ToLuaValue(L, choices))
			return 1
		}

		ms := huh.NewMultiSelect[string]().
			Title(title).
			Description(desc).
			Options(opts...).
			Value(&choices)
		if err := huh.NewForm(huh.NewGroup(ms)).Run(); err != nil {
			L.RaiseError("ws.ui.multiselect: %v", err)
			return 0
		}
		L.Push(ToLuaValue(L, choices))
		return 1
	}))

	e.L.SetField(t, "input", e.L.NewFunction(func(L *glua.LState) int {
		var title, desc, placeholder, val string
		switch first := L.CheckAny(1).(type) {
		case glua.LString:
			title = string(first)
		case *glua.LTable:
			title = first.RawGetString("title").String()
			if d := first.RawGetString("description"); d != glua.LNil {
				desc = d.String()
			}
			if p := first.RawGetString("placeholder"); p != glua.LNil {
				placeholder = p.String()
			}
			if def := first.RawGetString("default"); def != glua.LNil {
				val = def.String()
			}
		}

		if !isInteractiveTTY() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
			L.Push(glua.LString(val))
			return 1
		}

		inp := huh.NewInput().
			Title(title).
			Description(desc).
			Placeholder(placeholder).
			Value(&val)
		if err := huh.NewForm(huh.NewGroup(inp)).Run(); err != nil {
			L.RaiseError("ws.ui.input: %v", err)
			return 0
		}
		L.Push(glua.LString(val))
		return 1
	}))

	e.L.SetField(t, "password", e.L.NewFunction(func(L *glua.LState) int {
		var title, desc string
		switch first := L.CheckAny(1).(type) {
		case glua.LString:
			title = string(first)
		case *glua.LTable:
			title = first.RawGetString("title").String()
			if d := first.RawGetString("description"); d != glua.LNil {
				desc = d.String()
			}
		}

		if !isInteractiveTTY() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
			L.Push(glua.LString(""))
			return 1
		}

		var secret string
		inp := huh.NewInput().
			Title(title).
			Description(desc).
			EchoMode(huh.EchoModePassword).
			Value(&secret)
		if err := huh.NewForm(huh.NewGroup(inp)).Run(); err != nil {
			L.RaiseError("ws.ui.password: %v", err)
			return 0
		}
		L.Push(glua.LString(secret))
		return 1
	}))

	e.L.SetField(t, "confirm", e.L.NewFunction(func(L *glua.LState) int {
		var title, desc string
		val := false
		switch first := L.CheckAny(1).(type) {
		case glua.LString:
			title = string(first)
		case *glua.LTable:
			title = first.RawGetString("title").String()
			if d := first.RawGetString("description"); d != glua.LNil {
				desc = d.String()
			}
			if def := first.RawGetString("default"); def == glua.LTrue {
				val = true
			}
		}

		if !isInteractiveTTY() || os.Getenv("WS_NON_INTERACTIVE") == "1" {
			L.Push(glua.LBool(val))
			return 1
		}

		conf := huh.NewConfirm().
			Title(title).
			Description(desc).
			Value(&val)
		if err := huh.NewForm(huh.NewGroup(conf)).Run(); err != nil {
			L.RaiseError("ws.ui.confirm: %v", err)
			return 0
		}
		L.Push(glua.LBool(val))
		return 1
	}))

	e.L.SetField(t, "style", e.L.NewFunction(func(L *glua.LState) int {
		opts := L.CheckTable(1)
		text := L.CheckString(2)
		st := lipgloss.NewStyle()
		if opts.RawGetString("bold") == glua.LTrue {
			st = st.Bold(true)
		}
		if opts.RawGetString("italic") == glua.LTrue {
			st = st.Italic(true)
		}
		if fg := opts.RawGetString("fg"); fg != glua.LNil {
			st = st.Foreground(lipgloss.Color(fg.String()))
		}
		if bg := opts.RawGetString("bg"); bg != glua.LNil {
			st = st.Background(lipgloss.Color(bg.String()))
		}
		L.Push(glua.LString(st.Render(text)))
		return 1
	}))

	return t
}
