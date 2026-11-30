package doctor

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

func TestParseGit(t *testing.T) {
	good := map[string]string{
		"git version 2.46.0.windows.1\n":       "2.46.0.windows.1",
		"git version 2.43.0":                   "2.43.0",
		"\ngit version 2.50.1 (Apple Git-155)": "2.50.1",
	}
	for in, want := range good {
		if got, err := parseGit(in); err != nil || got != want {
			t.Errorf("parseGit(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "hello", "version 1.2"} {
		if _, err := parseGit(in); err == nil {
			t.Errorf("parseGit(%q) should fail", in)
		}
	}
}

func TestParseWingetPythonPip(t *testing.T) {
	type tc struct{ in, want string }
	ok := func(f func(string) (string, error), name string, cases []tc) {
		for _, c := range cases {
			if got, err := f(c.in); err != nil || got != c.want {
				t.Errorf("%s(%q) = %q, %v; want %q", name, c.in, got, err, c.want)
			}
		}
	}
	bad := func(f func(string) (string, error), name string, inputs ...string) {
		for _, in := range inputs {
			if got, err := f(in); err == nil {
				t.Errorf("%s(%q) = %q, want error", name, in, got)
			}
		}
	}
	ok(parseWinget, "parseWinget", []tc{{"v1.29.380\n", "1.29.380"}, {"1.9.25200", "1.9.25200"}})
	bad(parseWinget, "parseWinget", "", "winget", "not a version")
	ok(parsePython, "parsePython", []tc{{"Python 3.10.11\n", "3.10.11"}, {"\nPython 3.14.0rc1", "3.14.0rc1"}, {"Python 3.12", "3.12"}})
	bad(parsePython, "parsePython", "", "Python", "Python was not found; run without arguments to install", "hello")
	ok(parsePip, "parsePip", []tc{
		{"pip 26.2.1 from C:\\Users\\x\\site-packages\\pip (python 3.10)\n", "26.2.1"},
		{"pip 24.0 from /usr/lib/python3/dist-packages/pip (python 3.12)", "24.0"},
	})
	bad(parsePip, "parsePip", "", "pip", "No module named pip")
}

func TestChecksComposition(t *testing.T) {
	ids := func(goos string) string {
		var out []string
		for _, c := range Checks(goos) {
			out = append(out, c.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids("windows"); got != "git,winget,python,pip" {
		t.Errorf("windows: %s", got)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if got := ids(goos); got != "git,python,pip" {
			t.Errorf("%s: %s (winget must be Windows-only)", goos, got)
		}
	}
	if p := Checks("windows")[2].Program; p != "python" {
		t.Errorf("windows python program %q", p)
	}
	if p := Checks("linux")[1].Program; p != "python3" {
		t.Errorf("linux python program %q", p)
	}
	pip := Checks("windows")[3]
	if strings.Join(pip.Args, " ") != "-m pip --version" || pip.Program != "python" {
		t.Errorf("pip must run through python: %+v", pip)
	}
}

func TestNeverRunsPyLauncher(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "darwin"} {
		for _, c := range Checks(goos) {
			if p := strings.ToLower(c.Program); p == "py" || p == "py.exe" || p == "pymanager" {
				t.Errorf("%s: check %s runs the py launcher; it can install Python", goos, c.ID)
			}
		}
	}
}

func TestPathGuardWindows(t *testing.T) {
	g := pathGuard("windows")
	for _, p := range []string{
		`C:\Users\x\AppData\Local\Microsoft\WindowsApps\python3.9.exe`,
		`c:\users\x\appdata\local\microsoft\windowsapps\PYTHON.EXE`,
		`C:/Users/x/AppData/Local/Microsoft/WindowsApps/python.exe`,
		`C:\Program Files\WindowsApps\PythonSoftwareFoundation.Python.3.12\python.exe`,
	} {
		if g(p) == "" {
			t.Errorf("should reject %q", p)
		}
	}
	for _, p := range []string{
		`C:\Users\x\AppData\Local\Programs\Python\Python310\python.exe`,
		`C:\Python312\python.exe`,
		`C:\tools\MyWindowsAppsHelper\python.exe`,
	} {
		if r := g(p); r != "" {
			t.Errorf("should allow %q, got %q", p, r)
		}
	}
	if pathGuard("linux") != nil {
		t.Error("guard must not exist on linux")
	}
	if !strings.Contains(g(`C:\x\WindowsApps\python.exe`), "not run") {
		t.Error("reason should say the program was not run")
	}
}

func TestChecksCarryTheGuard(t *testing.T) {
	// git, python and pip can all open a dialog instead of answering (a Store
	// placeholder on Windows, a developer-tools shim on macOS).
	for _, goos := range []string{"windows", "darwin"} {
		for _, c := range Checks(goos) {
			switch c.ID {
			case "git", "python", "pip":
				if c.RejectPath == nil {
					t.Errorf("%s: %s has no path guard", goos, c.ID)
				}
			}
		}
	}
	for _, c := range Checks("linux") {
		if c.RejectPath != nil {
			t.Errorf("linux: %s must not be guarded", c.ID)
		}
	}
}

func TestHints(t *testing.T) {
	if h := Checks("windows")[1].Hint; !strings.Contains(h, "App Installer") {
		t.Errorf("winget hint: %q", h)
	}
	if h := pythonHint("windows"); !strings.Contains(h, "9NQ7512CXL7T") || !strings.Contains(h, "py install") {
		t.Errorf("python windows hint: %q", h)
	}
	if h := pythonHint("linux"); !strings.Contains(h, "apt install python3") {
		t.Errorf("python linux hint: %q", h)
	}
}

func TestGitCheckDefinition(t *testing.T) {
	c := Checks("windows")[0]
	if c.ID != "git" || c.Group != GroupCore || !c.Required || c.Program != "git" ||
		len(c.Args) != 1 || c.Args[0] != "--version" || c.Timeout != 5*time.Second || c.Parse == nil || c.Hint == "" {
		t.Errorf("unexpected git check: %+v", c)
	}
}

func TestAllChecksAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		for _, c := range Checks(goos) {
			if c.ID == "" || c.Name == "" || c.Group == "" || c.Program == "" || c.Parse == nil || c.Hint == "" || c.Timeout <= 0 {
				t.Errorf("%s: incomplete check %+v", goos, c)
			}
			if strings.ContainsAny(c.Program, `/\ `) {
				t.Errorf("program must be a bare name: %q", c.Program)
			}
			if goos == "windows" {
				if seen[c.ID] {
					t.Errorf("duplicate id %q", c.ID)
				}
				seen[c.ID] = true
			}
		}
	}
}

func TestFilterAndGroupNames(t *testing.T) {
	all := []check.Check{{ID: "a", Group: "core"}, {ID: "b", Group: "web"}, {ID: "c", Group: "core"}}
	if got := GroupNames(all); strings.Join(got, ",") != "core,web" {
		t.Errorf("GroupNames = %v", got)
	}
	if got, err := Filter(all, ""); err != nil || len(got) != 3 {
		t.Errorf("empty group: %v %v", got, err)
	}
	if got, err := Filter(all, "core"); err != nil || len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Errorf("core: %v %v", got, err)
	}
	if _, err := Filter(all, "nope"); err == nil || !strings.Contains(err.Error(), "core, web") {
		t.Errorf("unknown group error: %v", err)
	}
}

func TestRenderStatesAndOptionalWording(t *testing.T) {
	results := []check.Result{
		{Name: "Git", Group: "core", Required: true, Status: check.StatusOK, Version: "2.46.0"},
		{Name: "Python", Group: "core", Required: true, Status: check.StatusOK, Version: "3.10.11", Slow: true, Duration: 2400 * time.Millisecond},
		{Name: "winget", Group: "core", Required: true, Status: check.StatusMissing, Detail: "not found on PATH", Hint: "fix it"},
		{Name: "Node.js", Group: "web", Status: check.StatusMissing, Detail: "not found on PATH", Hint: "install node"},
		{Name: "npm", Group: "web", Status: check.StatusBroken, Detail: "exited with code 1"},
		{Name: "pnpm", Group: "web", Status: check.StatusTimedOut, Detail: "no answer within 15s"},
		{Name: "code", Group: "web", Status: check.StatusNotChecked, Detail: "skipped"},
	}
	var buf bytes.Buffer
	if err := Render(&buf, results); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"hirad doctor", "\ncore\n", "\nweb\n",
		"3.10.11 (slow: 2.4s)",
		"MISSING", "fix: fix it",
		"optional", "fix: install node",
		"warning", "skipped",
		"Summary: 2 ok, 2 missing, 1 broken, 1 timed out, 1 not checked, 1 slow",
		"Result: a required check did not pass",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Error("output must not contain color escapes")
	}
	// A group header appears once per group, in result order.
	if strings.Count(out, "\ncore\n") != 1 || strings.Index(out, "\ncore\n") > strings.Index(out, "\nweb\n") {
		t.Errorf("group headers wrong:\n%s", out)
	}
	// No fix hint for passing checks.
	if strings.Contains(out, "fix: 2.46") {
		t.Error("hint printed for OK check")
	}
}

func TestRenderEmptyAndAllOK(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, nil); err != nil || !strings.Contains(buf.String(), "nothing checked") {
		t.Errorf("empty: %v %q", err, buf.String())
	}
	buf.Reset()
	Render(&buf, []check.Result{{Name: "Git", Group: "core", Required: true, Status: check.StatusOK, Version: "1"}})
	if !strings.Contains(buf.String(), "all required checks passed") {
		t.Errorf("%q", buf.String())
	}
}
