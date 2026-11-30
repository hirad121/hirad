package check

import (
	"os"
	"strings"
	"sync"
)

// Guards decide whether a resolved program may be run for a version probe.
// They are shared by `doctor` and `env` so both refuse the same things.

// IsWindowsAppsPath reports whether path is under a WindowsApps folder, where
// Microsoft Store placeholders (App execution aliases) live.
func IsWindowsAppsPath(path string) bool {
	return strings.Contains(strings.ToLower(strings.ReplaceAll(path, "/", `\`)), `\windowsapps\`)
}

// appleShims are the /usr/bin programs that, on a Mac without developer tools,
// open an install dialog instead of running.
var appleShims = map[string]bool{
	"git": true, "python3": true, "pip3": true, "make": true, "gcc": true, "g++": true,
	"clang": true, "clang++": true, "cc": true, "c++": true, "svn": true, "swift": true,
	"xcrun": true, "ld": true, "ar": true, "lldb": true,
}

// IsAppleShim reports whether path is one of the macOS developer-tool shims.
func IsAppleShim(path string) bool {
	rest, ok := strings.CutPrefix(path, "/usr/bin/")
	return ok && appleShims[rest]
}

// DevToolsInstalled reports whether macOS developer tools (Command Line Tools
// or Xcode) can be confirmed, from files only; nothing is run. A custom
// `xcode-select -s` location is not found, so "false" means "could not confirm".
func DevToolsInstalled(getenv func(string) string, exists func(string) bool) bool {
	candidates := []string{
		"/Library/Developer/CommandLineTools/usr/bin/git",
		"/Applications/Xcode.app/Contents/Developer/usr/bin/git",
	}
	if d := strings.TrimRight(getenv("DEVELOPER_DIR"), "/"); d != "" {
		candidates = append(candidates, d+"/usr/bin/git")
	}
	for _, c := range candidates {
		if exists(c) {
			return true
		}
	}
	return false
}

var (
	hostToolsOnce sync.Once
	hostToolsOK   bool
)

// HostDevToolsInstalled is DevToolsInstalled on the real machine, computed once.
func HostDevToolsInstalled() bool {
	hostToolsOnce.Do(func() {
		hostToolsOK = DevToolsInstalled(os.Getenv, func(p string) bool {
			_, err := os.Stat(p)
			return err == nil
		})
	})
	return hostToolsOK
}

// Reasons shown when a program is not run.
const (
	ReasonStoreAlias = "Microsoft Store placeholder (WindowsApps), not run; install the tool or turn off its App execution alias"
	ReasonAppleShim  = "macOS developer tools could not be confirmed: this program is a shim that may open an install dialog, so it was not run; check 'xcode-select -p' or run 'xcode-select --install'"
)

// PathGuard returns the guard for goos (nil when none applies): the
// WindowsApps guard on Windows, the developer-tools shim guard on macOS.
// installed is called lazily, only for a shim path.
func PathGuard(goos string, installed func() bool) func(path string) string {
	switch goos {
	case "windows":
		return func(path string) string {
			if IsWindowsAppsPath(path) {
				return ReasonStoreAlias
			}
			return ""
		}
	case "darwin":
		return func(path string) string {
			if IsAppleShim(path) && !installed() {
				return ReasonAppleShim
			}
			return ""
		}
	}
	return nil
}
