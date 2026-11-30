package check

import "testing"

func TestIsWindowsAppsPath(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\Users\x\AppData\Local\Microsoft\WindowsApps\python3.exe`: true,
		`c:/users/x/appdata/local/microsoft/windowsapps/python.exe`:  true,
		`C:\Program Files\WindowsApps\Foo\foo.exe`:                   true,
		`C:\Python310\python.exe`:                                    false,
		`C:\WindowsAppsX\python.exe`:                                 false,
		`/usr/bin/python3`:                                           false,
	} {
		if got := IsWindowsAppsPath(p); got != want {
			t.Errorf("IsWindowsAppsPath(%q) = %v", p, got)
		}
	}
}

func TestIsAppleShim(t *testing.T) {
	for p, want := range map[string]bool{
		"/usr/bin/git": true, "/usr/bin/python3": true, "/usr/bin/clang": true,
		"/usr/bin/bash": false, "/usr/bin/curl": false, "/opt/homebrew/bin/git": false,
		"/usr/local/bin/git": false, "/usr/bin/sub/git": false, "git": false,
	} {
		if got := IsAppleShim(p); got != want {
			t.Errorf("IsAppleShim(%q) = %v", p, got)
		}
	}
}

func TestDevToolsInstalled(t *testing.T) {
	none := func(string) string { return "" }
	has := func(set ...string) func(string) bool {
		return func(p string) bool {
			for _, s := range set {
				if s == p {
					return true
				}
			}
			return false
		}
	}
	if DevToolsInstalled(none, has()) {
		t.Error("nothing present must be false")
	}
	if !DevToolsInstalled(none, has("/Library/Developer/CommandLineTools/usr/bin/git")) {
		t.Error("Command Line Tools")
	}
	if !DevToolsInstalled(none, has("/Applications/Xcode.app/Contents/Developer/usr/bin/git")) {
		t.Error("Xcode")
	}
	dev := func(k string) string {
		if k == "DEVELOPER_DIR" {
			return "/opt/xc/Developer/"
		}
		return ""
	}
	if !DevToolsInstalled(dev, has("/opt/xc/Developer/usr/bin/git")) {
		t.Error("DEVELOPER_DIR")
	}
	if DevToolsInstalled(dev, has("/elsewhere/usr/bin/git")) {
		t.Error("unrelated git must not count")
	}
}

func TestHostDevToolsInstalledIsStable(t *testing.T) {
	// The real answer depends on the machine; it must not change between calls
	// (it is computed once) and must not panic anywhere.
	first := HostDevToolsInstalled()
	if HostDevToolsInstalled() != first {
		t.Error("HostDevToolsInstalled must be computed once")
	}
}

func TestPathGuard(t *testing.T) {
	missing := func() bool { return false }
	present := func() bool { return true }
	panicking := func() bool { t.Fatal("installed() must not be called"); return false }

	if PathGuard("linux", missing) != nil {
		t.Error("no guard on linux")
	}
	win := PathGuard("windows", panicking)
	if win(`C:\Users\x\AppData\Local\Microsoft\WindowsApps\python3.exe`) != ReasonStoreAlias || win(`C:\Python310\python.exe`) != "" {
		t.Error("windows guard")
	}
	mac := PathGuard("darwin", missing)
	if mac("/usr/bin/git") != ReasonAppleShim {
		t.Error("shim without tools must be refused")
	}
	if mac("/opt/homebrew/bin/git") != "" {
		t.Error("a Homebrew git is not a shim")
	}
	if PathGuard("darwin", present)("/usr/bin/git") != "" {
		t.Error("shim with tools may run")
	}
	// installed() is only consulted for shim paths.
	if PathGuard("darwin", panicking)("/opt/homebrew/bin/git") != "" {
		t.Error("non-shim path")
	}
}
