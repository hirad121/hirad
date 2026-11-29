//go:build darwin

package env

import (
	"regexp"
	"testing"
)

// Runs the real macOS probes on the host (CI: macos runners, added in E6).
func TestHostNativeDarwin(t *testing.T) {
	n := Host{}.Native()
	if !regexp.MustCompile(`^\d+(\.\d+)*$`).MatchString(n.OSVersion) {
		t.Errorf("version from sw_vers: %q", n.OSVersion)
	}
	if n.Distro != "macOS" {
		t.Errorf("distro %q", n.Distro)
	}
	if n.Machine != "amd64" && n.Machine != "arm64" {
		t.Errorf("machine %q", n.Machine)
	}
	if n.Elevated == nil {
		t.Error("elevation unknown")
	}
	if n.ParentProcess == "" {
		t.Error("parent process from ps unknown")
	}
}
