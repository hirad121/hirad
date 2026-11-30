package env

import (
	"strings"

	"github.com/hirad121/hirad/internal/check"
)

// Classes of a program found on PATH.
const (
	ClassSystem      = "system"
	ClassSystemShim  = "system_shim"  // macOS /usr/bin developer-tool shim
	ClassStoreAlias  = "store_alias"  // Windows App execution alias under WindowsApps
	ClassWSLLauncher = "wsl_launcher" // Windows bash.exe that starts WSL
	ClassGitBash     = "git_bash"
	ClassHomebrew    = "homebrew"
	ClassOther       = "other"
)

// classify names where a program comes from. It looks at the path only; nothing
// is run.
func classify(goos, tool, path string) string {
	switch goos {
	case "windows":
		p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
		switch {
		case check.IsWindowsAppsPath(p):
			return ClassStoreAlias
		case tool == "bash" && (strings.HasSuffix(p, `\system32\bash.exe`) || strings.HasSuffix(p, `\sysnative\bash.exe`) || strings.HasSuffix(p, `\syswow64\bash.exe`)):
			return ClassWSLLauncher
		case tool == "bash" && strings.Contains(p, `\git\`) && strings.HasSuffix(p, `\bash.exe`):
			return ClassGitBash
		case strings.Contains(p, `\windows\system32\`):
			return ClassSystem
		}
	case "darwin":
		switch {
		case check.IsAppleShim(path):
			return ClassSystemShim
		case hasAnyPrefix(path, "/usr/bin/", "/bin/", "/usr/sbin/", "/sbin/"):
			return ClassSystem
		case strings.HasPrefix(path, "/opt/homebrew/"):
			return ClassHomebrew
		}
	default:
		switch {
		case hasAnyPrefix(path, "/usr/bin/", "/bin/", "/usr/sbin/", "/sbin/"):
			return ClassSystem
		case strings.HasPrefix(path, "/home/linuxbrew/.linuxbrew/"):
			return ClassHomebrew
		}
	}
	return ClassOther
}

// installRoot names the installation a path belongs to, so several entry points
// of one install (Git for Windows puts bin, cmd, usr\bin and ucrt64\bin on PATH)
// count once. Everything else is its own install.
func installRoot(goos, path string) string {
	if goos == "windows" {
		p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
		if i := strings.Index(p, `\git\`); i >= 0 {
			return p[:i+len(`\git\`)]
		}
		return p
	}
	return path
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
