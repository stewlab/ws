package main

import (
	"encoding/json"
	"fmt"
	"os"

	"ws/internal/config"
	"ws/internal/osinfo"
	"ws/internal/qemu"
)

// Summary returns a JSON summary of ws capabilities, distros, and default config in Wasm32 environments.
func Summary() string {
	cfg := config.DefaultConfig()
	payload := map[string]any{
		"engine":   "ws-wasm32",
		"version":  cfg.Version,
		"security": cfg.Security,
		"distros":  osinfo.List(),
		"arch":     qemu.NormalizeArch("native"),
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b)
}

func main() {
	registerWasmCallbacks()
	if len(os.Args) > 1 && os.Args[1] == "--summary" {
		fmt.Println(Summary())
		return
	}
	fmt.Println(Summary())
	wasmWait()
}
