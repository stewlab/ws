//go:build js && wasm

package main

import (
	"syscall/js"
)

func registerWasmCallbacks() {
	js.Global().Set("wsSummary", js.FuncOf(func(this js.Value, args []js.Value) any {
		return Summary()
	}))
}

func wasmWait() {
	select {}
}
