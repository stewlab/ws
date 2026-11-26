//go:build !(js && wasm)

package main

func registerWasmCallbacks() {}

func wasmWait() {}
