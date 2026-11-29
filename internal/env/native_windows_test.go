//go:build windows

package env

import (
	"regexp"
	"testing"
)

// Runs the real Windows probes on the host (CI: windows-latest, windows-11-arm).
func TestHostNativeWindows(t *testing.T) {
	n := Host{}.Native()
	if !regexp.MustCompile(`^10\.0\.\d+$`).MatchString(n.OSVersion) {
		t.Errorf("version from RtlGetVersion: %q", n.OSVersion)
	}
	if n.Distro == "" {
		t.Error("distro empty")
	}
	if n.Machine != "amd64" && n.Machine != "arm64" {
		t.Errorf("machine from IsWow64Process2: %q", n.Machine)
	}
	if n.Elevated == nil {
		t.Error("elevation unknown")
	}
	if n.ParentProcess == "" {
		t.Error("parent process unknown")
	}
	// CodePage may be 0 on a runner without a console; no assertion.
}
