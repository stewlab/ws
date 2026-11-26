package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"

	"github.com/spf13/cobra"
)

func newWasmCommand(wsRoot string) *cobra.Command {
	wasmCmd := &cobra.Command{
		Use:   "wasm",
		Short: "WebAssembly (wasm32) compilation and browser container export helpers",
	}

	var flagOut string
	buildCmd := &cobra.Command{
		Use:   "build",
		Short: "Compile ws-wasm.wasm (GOOS=js GOARCH=wasm) for in-browser config & audit execution",
		RunE: func(cmd *cobra.Command, args []string) error {
			out := flagOut
			if out == "" {
				out = filepath.Join(wsRoot, "ws.wasm")
			}
			fmt.Printf("[ws] Compiling ws WebAssembly binary to %s (GOOS=js GOARCH=wasm)...\n", out)
			c := exec.Command("go", "build", "-o", out, "./cmd/ws-wasm")
			c.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return fmt.Errorf("wasm compilation failed: %w", err)
			}
			fmt.Printf("[ws] ✓ Successfully built %s\n", out)
			return nil
		},
	}
	buildCmd.Flags().StringVarP(&flagOut, "out", "o", "", "Output path for ws.wasm (default ./ws.wasm)")

	var flagImage string
	var flagExportOut string
	exportCmd := &cobra.Command{
		Use:   "export",
		Short: "Export an OCI/spod container image as a browser-runnable wasm bundle (via container2wasm / c2w)",
		RunE: func(cmd *cobra.Command, args []string) error {
			image := flagImage
			if image == "" {
				image = "alpine:latest"
			}
			out := flagExportOut
			if out == "" {
				out = filepath.Join(wsRoot, "container.wasm")
			}

			// Check if c2w (container2wasm) is installed
			c2wPath, err := exec.LookPath("c2w")
			if err != nil {
				fmt.Printf("[ws] Note: 'c2w' (container2wasm) is not currently installed on the host.\n")
				fmt.Printf("[ws] container2wasm packages any Linux OCI/spod image into a standalone WebAssembly (.wasm) VM that boots inside web browsers (TinyEMU/QEMU-Wasm).\n")
				fmt.Printf("[ws] To install c2w:\n")
				fmt.Printf("       curl -fsSL https://github.com/ktock/container2wasm/releases/latest/download/c2w-%s-%s.tar.gz | tar -xz\n", goruntime.GOOS, goruntime.GOARCH)
				fmt.Printf("       sudo mv c2w /usr/local/bin/\n")
				fmt.Printf("[ws] To convert manually once installed:\n")
				fmt.Printf("       c2w %s %s\n", image, out)
				return nil
			}

			fmt.Printf("[ws] Converting image %s to browser wasm bundle %s via %s...\n", image, out, c2wPath)
			c := exec.Command(c2wPath, image, out)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			return c.Run()
		},
	}
	exportCmd.Flags().StringVarP(&flagImage, "image", "i", "", "Container image tag to convert (default alpine:latest)")
	exportCmd.Flags().StringVarP(&flagExportOut, "out", "o", "", "Output path for container wasm bundle")

	wasmCmd.AddCommand(buildCmd, exportCmd)
	return wasmCmd
}
