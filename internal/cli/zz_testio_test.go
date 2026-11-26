package cli

import (
	"io"
	"os"
)

// captureStdout captures everything written to stdout during fn.
func captureStdout(t interface{ Helper() }, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	data, _ := io.ReadAll(r)
	return string(data)
}

func mkdirAll(path string) error { return os.MkdirAll(path, 0755) }

func osWriteFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}
