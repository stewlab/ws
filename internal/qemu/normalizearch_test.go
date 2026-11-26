package qemu

import "testing"

// TestNormalizeArchNativeCanonical pins the invariant the darwin CI run
// exposed: NormalizeArch("native") must return the SAME canonical spelling
// that NormalizeArch applies to explicit inputs (and that config.Save
// writes), on every GOARCH — previously native on arm64 returned raw
// "arm64" while saves normalized to "aarch64".
func TestNormalizeArchNativeCanonical(t *testing.T) {
	if got, want := NormalizeArch("arm64"), "aarch64"; got != want {
		t.Fatalf("NormalizeArch(arm64) = %q, want %q", got, want)
	}
	if got, want := NormalizeArch(NormalizeArch("native")), NormalizeArch("native"); got != want {
		t.Fatalf("native must be a fixed point of normalization: %q vs %q", got, want)
	}
}
