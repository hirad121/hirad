//go:build linux

package env

import "testing"

// Runs the real Linux probes on the host (CI: ubuntu runners, native arm64).
func TestHostNativeLinux(t *testing.T) {
	n := Host{}.Native()
	if n.OSVersion == "" {
		t.Error("kernel release not read from /proc")
	}
	if n.Machine == "" {
		t.Error("machine not read from uname")
	}
	if n.Elevated == nil {
		t.Error("elevation unknown")
	}
	if n.ParentProcess == "" {
		t.Error("parent process not read from /proc")
	}
}
