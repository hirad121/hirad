package env

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

func tool(r Report, name string) Tool {
	for _, t := range r.Tools {
		if t.Name == name {
			return t
		}
	}
	panic("no tool " + name)
}

func classes(t Tool) string {
	var c []string
	for _, h := range t.Hits {
		c = append(c, h.Class)
	}
	return strings.Join(c, ",")
}

func hasFinding(r Report, rule string) bool { return hasRule(r, rule) }

// ownerWindows is the situation found on the owner's PC: WSL bash first on PATH,
// Git Bash installed but not on PATH, a Store python3 alias, two npm installs.
func ownerWindows() fakeSystem {
	s := fakeSystem{
		goos: "windows", goarch: "amd64", home: `C:\Users\hirad`,
		env: map[string]string{
			"PATH": strings.Join([]string{
				`C:\Program Files\Git\cmd`, `C:\WINDOWS\system32`,
				`C:\Users\hirad\AppData\Local\Microsoft\WindowsApps`, `C:\Program Files\nodejs`,
				`C:\Users\hirad\AppData\Roaming\npm`, `C:\Python310`,
			}, ";"),
			"ProgramFiles": `C:\Program Files`,
		},
		outs: map[string]string{
			`C:\Program Files\Git\cmd\git.exe|--version`: "git version 2.46.0.windows.1\n",
			`C:\Program Files\nodejs\node.exe|--version`: "v26.13.1\n",
			`C:\Python310\python.exe|--version`:          "Python 3.10.11\n",
		},
	}
	return s.withFiles(
		`C:\Program Files\Git\cmd\git.exe`, `C:\WINDOWS\system32\bash.exe`,
		`C:\Users\hirad\AppData\Local\Microsoft\WindowsApps\python3.exe`,
		`C:\Program Files\nodejs\node.exe`, `C:\Program Files\nodejs\npm.cmd`,
		`C:\Users\hirad\AppData\Roaming\npm\npm.cmd`, `C:\Python310\python.exe`,
		`C:\Program Files\Git\bin\bash.exe`)
}

func TestOwnerWindowsSituation(t *testing.T) {
	r := collect(ownerWindows())
	if r.Path.Entries != 6 || r.Path.RelativeEntries != 0 || r.Path.NetworkEntries != 0 {
		t.Errorf("path: %+v", r.Path)
	}
	if got := tool(r, "git"); got.Status != "ok" || got.Version != "2.46.0.windows.1" || classes(got) != ClassOther {
		t.Errorf("git: %+v", got)
	}
	bash := tool(r, "bash")
	if bash.Status != "not_checked" || bash.Detail != reasonWSL || classes(bash) != ClassWSLLauncher {
		t.Errorf("bash must be refused as the WSL launcher: %+v", bash)
	}
	py3 := tool(r, "python3")
	if py3.Status != "not_checked" || py3.Detail != check.ReasonStoreAlias || classes(py3) != ClassStoreAlias {
		t.Errorf("python3: %+v", py3)
	}
	if py3.Hits[0].Path != `~\AppData\Local\Microsoft\WindowsApps\python3.exe` {
		t.Errorf("home must be redacted: %q", py3.Hits[0].Path)
	}
	if py := tool(r, "python"); py.Status != "ok" || py.Version != "3.10.11" {
		t.Errorf("python: %+v", py)
	}
	npm := tool(r, "npm")
	if npm.Status != "not_checked" || npm.Detail != reasonBatch || !npm.Duplicate || len(npm.Hits) != 2 {
		t.Errorf("npm: %+v", npm)
	}
	if n := tool(r, "node"); n.Status != "ok" || n.Version != "26.13.1" {
		t.Errorf("node: %+v", n)
	}
	for _, name := range []string{"gh", "go", "docker"} {
		if got := tool(r, name); got.Status != "missing" || got.Hits == nil || len(got.Hits) != 0 || got.Detail != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, rule := range []string{"bash_is_wsl", "duplicate_tool", "store_alias_first"} {
		if !hasFinding(r, rule) {
			t.Errorf("missing finding %s: %v", rule, findingRules(r))
		}
	}
	if hasFinding(r, "git_bash_not_on_path") {
		t.Errorf("bash_is_wsl already names Git Bash, do not say it twice: %v", findingRules(r))
	}
	if r.Path.GitBash != `C:\Program Files\Git\bin\bash.exe` {
		t.Errorf("git bash: %q", r.Path.GitBash)
	}
	for _, f := range r.Findings {
		if f.Rule == "bash_is_wsl" && !strings.Contains(f.Hint, `& 'C:\Program Files\Git\bin\bash.exe' script.sh`) {
			t.Errorf("hint should name Git Bash: %q", f.Hint)
		}
	}
	if hasFinding(r, "relative_path_entry") {
		t.Error("no relative entries here")
	}
}

// The windows-latest runner: Git for Windows puts four entry points of ONE
// install on PATH. That is not a duplicate.
func TestOneGitForWindowsInstallIsNotADuplicate(t *testing.T) {
	root := `C:\Program Files\Git`
	s := fakeSystem{
		goos: "windows", goarch: "amd64",
		env: map[string]string{"PATH": strings.Join([]string{root + `\ucrt64\bin`, root + `\usr\bin`, root + `\bin`, root + `\cmd`, `C:\Windows\system32`}, ";")},
		outs: map[string]string{
			root + `\ucrt64\bin\git.exe|--version`: "git version 2.56.1.windows.1\n",
			root + `\usr\bin\bash.exe|--version`:   "GNU bash, version 5.3.15(1)-release\n",
		},
	}.withFiles(root+`\ucrt64\bin\git.exe`, root+`\bin\git.exe`, root+`\cmd\git.exe`,
		root+`\usr\bin\bash.exe`, root+`\bin\bash.exe`, `C:\Windows\system32\bash.exe`)
	r := collect(s)
	git, bash := tool(r, "git"), tool(r, "bash")
	if len(git.Hits) != 3 || git.Duplicate {
		t.Errorf("git: one install, three entry points: %+v", git)
	}
	if len(bash.Hits) != 3 || bash.Duplicate || bash.Hits[0].Class != ClassGitBash {
		t.Errorf("bash: Git Bash and a WSL launcher are not duplicate installs: %+v", bash)
	}
	if hasFinding(r, "duplicate_tool") || hasFinding(r, "bash_is_wsl") {
		t.Errorf("findings: %v", findingRules(r))
	}
	if installRoot("windows", root+`\cmd\git.exe`) != installRoot("windows", `c:/program files/git/bin/git.exe`) {
		t.Error("installRoot must ignore case and slash style")
	}
	if installRoot("windows", `C:\a\x.exe`) == installRoot("windows", `C:\b\x.exe`) || installRoot("linux", "/a/x") == installRoot("linux", "/b/x") {
		t.Error("other paths are their own install")
	}
}

func TestGitBashHintFollowsTheShell(t *testing.T) {
	hint := func(s fakeSystem, rule string) string {
		for _, f := range collect(s).Findings {
			if f.Rule == rule {
				return f.Hint
			}
		}
		return "<none>"
	}
	s := ownerWindows()
	if h := hint(s, "bash_is_wsl"); !strings.Contains(h, "& 'C:\\Program Files\\Git\\bin\\bash.exe' script.sh") {
		t.Errorf("powershell syntax: %q", h)
	}
	s.native.ParentProcess = "cmd.exe"
	if h := hint(s, "bash_is_wsl"); !strings.Contains(h, `"C:\Program Files\Git\bin\bash.exe" script.sh`) || strings.Contains(h, "& '") {
		t.Errorf("cmd syntax: %q", h)
	}
	// No bash on PATH at all, Git Bash installed: the info finding appears once.
	s = ownerWindows()
	s.env["PATH"] = `C:\Program Files\Git\cmd`
	s.native.ParentProcess = "pwsh.exe"
	r := collect(s)
	n := 0
	for _, f := range r.Findings {
		if f.Rule == "git_bash_not_on_path" {
			n++
		}
	}
	if n != 1 || hasFinding(r, "bash_is_wsl") {
		t.Errorf("findings: %v", findingRules(r))
	}
}

func TestGitBashOnPathIsNotReportedMissing(t *testing.T) {
	s := ownerWindows()
	s.env["PATH"] = `C:\Program Files\Git\bin;` + s.env["PATH"]
	s.outs[`C:\Program Files\Git\bin\bash.exe|--version`] = "GNU bash, version 5.2.26(1)-release (x86_64-pc-msys)\n"
	r := collect(s)
	bash := tool(r, "bash")
	if bash.Status != "ok" || bash.Version != "5.2.26" || bash.Hits[0].Class != ClassGitBash || len(bash.Hits) != 2 {
		t.Errorf("bash: %+v", bash)
	}
	if hasFinding(r, "bash_is_wsl") || hasFinding(r, "git_bash_not_on_path") {
		t.Errorf("findings: %v", findingRules(r))
	}
	// A WSL launcher shadowed by Git Bash is not a duplicate install worth a finding.
	if hasFinding(r, "duplicate_tool") && userInstalled(bash) >= 2 {
		t.Error("WSL launcher must not count as an installed copy")
	}
}

func unixSys(goos string, path string, files ...string) fakeSystem {
	return fakeSystem{goos: goos, goarch: "amd64", env: map[string]string{"PATH": path}, outs: map[string]string{}}.withFiles(files...)
}

func TestSymlinkAndRepeatedEntriesAreNotDuplicates(t *testing.T) {
	s := unixSys("linux", "/usr/bin:/bin:/usr/bin:/usr/local/bin", "/usr/bin/git", "/bin/git", "/usr/local/bin/git")
	s.ids = map[string]string{"/bin/git": "/usr/bin/git"} // /bin is a symlink to /usr/bin
	s.outs["/usr/bin/git|--version"] = "git version 2.43.0\n"
	g := tool(collect(s), "git")
	if len(g.Hits) != 2 || g.Hits[0].Path != "/usr/bin/git" || g.Hits[1].Path != "/usr/local/bin/git" {
		t.Errorf("hits: %+v", g.Hits)
	}
	if g.Hits[0].Order != 1 || g.Hits[1].Order != 2 {
		t.Errorf("order: %+v", g.Hits)
	}

	s = unixSys("linux", "/usr/bin:/bin:/usr/bin", "/usr/bin/git", "/bin/git")
	s.ids = map[string]string{"/bin/git": "/usr/bin/git"}
	s.outs["/usr/bin/git|--version"] = "git version 2.43.0\n"
	if g := tool(collect(s), "git"); len(g.Hits) != 1 || g.Duplicate {
		t.Errorf("one file via several entries is one hit: %+v", g)
	}
}

func TestSystemCopyShadowedByInstalledCopyIsNotAFinding(t *testing.T) {
	s := unixSys("linux", "/usr/local/bin:/usr/bin", "/usr/local/bin/python", "/usr/bin/python")
	s.outs["/usr/local/bin/python|--version"] = "Python 3.13.1\n"
	r := collect(s)
	if p := tool(r, "python"); !p.Duplicate || len(p.Hits) != 2 {
		t.Errorf("duplicate is a fact: %+v", p)
	}
	if hasFinding(r, "duplicate_tool") {
		t.Errorf("a system copy under an installed one is normal: %v", findingRules(r))
	}
	s = unixSys("linux", "/usr/local/bin:/opt/py/bin:/usr/bin", "/usr/local/bin/python", "/opt/py/bin/python", "/usr/bin/python")
	s.outs["/usr/local/bin/python|--version"] = "Python 3.13.1\n"
	if r := collect(s); !hasFinding(r, "duplicate_tool") {
		t.Errorf("two installed copies: %v", findingRules(r))
	}
}

func TestNonExecutableAndDirectoriesAreNotHits(t *testing.T) {
	s := unixSys("linux", "/a:/b:/c", "/c/git")
	s.stat["/a/git"] = FileState{Exists: true, Executable: false}
	s.stat["/b/git"] = FileState{Exists: true, Dir: true, Executable: true}
	s.outs["/c/git|--version"] = "git version 2.1.0\n"
	g := tool(collect(s), "git")
	if len(g.Hits) != 1 || g.Hits[0].Path != "/c/git" {
		t.Errorf("hits: %+v", g.Hits)
	}
}

func TestWindowsPathExtOrder(t *testing.T) {
	s := fakeSystem{goos: "windows", goarch: "amd64", env: map[string]string{"PATH": `C:\bin`}, outs: map[string]string{}}.
		withFiles(`C:\bin\git.cmd`, `C:\bin\git.exe`)
	g := tool(collect(s), "git")
	if len(g.Hits) != 1 || g.Hits[0].Path != `C:\bin\git.exe` {
		t.Errorf("default PATHEXT tries .exe before .cmd: %+v", g.Hits)
	}
	s.env["PATHEXT"] = ".CMD;.EXE"
	g = tool(collect(s), "git")
	if len(g.Hits) != 1 || g.Hits[0].Path != `C:\bin\git.cmd` {
		t.Errorf("PATHEXT order must win: %+v", g.Hits)
	}
	if g.Status != "not_checked" || g.Detail != reasonBatch {
		t.Errorf("a .cmd is never run: %+v", g)
	}
	// Windows file names are case-insensitive.
	s = fakeSystem{goos: "windows", goarch: "amd64", env: map[string]string{"PATH": `c:\BIN`}, outs: map[string]string{}}.withFiles(`C:\bin\GIT.EXE`)
	if g := tool(collect(s), "git"); len(g.Hits) != 1 {
		t.Errorf("case-insensitive: %+v", g.Hits)
	}
}

func TestRelativeEmptyAndNetworkEntriesAreNeverSearched(t *testing.T) {
	var calls []string
	s := fakeSystem{goos: "windows", goarch: "amd64", statCalls: &calls, outs: map[string]string{},
		env: map[string]string{"PATH": `;.;bin;C:;\\server\share;"C:\good";\\?\C:\local`}}.
		withFiles(`C:\good\git.exe`, `\\?\C:\local\git.exe`)
	s.stat[`\\server\share\git.exe`] = FileState{Exists: true, Executable: true}
	s.stat[`bin\git.exe`] = FileState{Exists: true, Executable: true}
	r := collect(s)
	if r.Path.Entries != 7 || r.Path.EmptyEntries != 1 || r.Path.RelativeEntries != 3 || r.Path.NetworkEntries != 1 {
		t.Errorf("path: %+v", r.Path)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, `\\server`) || strings.HasPrefix(strings.ToLower(c), "bin") || strings.HasPrefix(c, `.\`) || strings.HasPrefix(c, `C:git`) {
			t.Errorf("searched an entry it must skip: %q", c)
		}
	}
	if g := tool(r, "git"); len(g.Hits) != 2 {
		t.Errorf("quoted and extended-path entries are searched: %+v", g.Hits)
	}
	find := func(r Report, rule string) Finding {
		for _, x := range r.Findings {
			if x.Rule == rule {
				return x
			}
		}
		return Finding{}
	}
	if f := find(r, "relative_path_entry"); f.Severity != SeverityWarn || !strings.Contains(f.Message, "3 relative entries") {
		t.Errorf("relative finding: %+v", f)
	}
	if f := find(r, "empty_path_entry"); f.Severity != SeverityReview || !strings.Contains(f.Message, "1 empty entry (often a stray semicolon)") {
		t.Errorf("empty finding on Windows is a hedged review: %+v", f)
	}

	s = unixSys("linux", "/usr/bin::bin:.", "/usr/bin/git")
	s.outs["/usr/bin/git|--version"] = "git version 2.43.0\n"
	r = collect(s)
	if r.Path.EmptyEntries != 1 || r.Path.RelativeEntries != 2 {
		t.Errorf("unix: %+v", r.Path)
	}
	if f := find(r, "empty_path_entry"); f.Severity != SeverityWarn {
		t.Errorf("an empty entry means the current folder on Unix: %+v", f)
	}
	if f := find(r, "relative_path_entry"); !strings.Contains(f.Message, "2 relative entries") {
		t.Errorf("unix relative: %+v", f)
	}
	// Singular wording and only-empty case.
	s = unixSys("linux", "/usr/bin:", "/usr/bin/git")
	s.outs["/usr/bin/git|--version"] = "git version 2.43.0\n"
	r = collect(s)
	if hasFinding(r, "relative_path_entry") || !strings.Contains(find(r, "empty_path_entry").Message, "1 empty entry;") {
		t.Errorf("only-empty: %v %+v", findingRules(r), find(r, "empty_path_entry"))
	}
	if plural(1, "entry", "entries") != "entry" || plural(2, "entry", "entries") != "entries" {
		t.Error("plural")
	}
}

func TestPathCaps(t *testing.T) {
	var dirs []string
	for i := 0; i < 600; i++ {
		dirs = append(dirs, fmt.Sprintf("/d%d", i))
	}
	s := unixSys("linux", strings.Join(dirs, ":"), "/d511/git", "/d512/node")
	s.outs["/d511/git|--version"] = "git version 2.1.0\n"
	r := collect(s)
	if r.Path.Entries != 600 {
		t.Errorf("entries are counted in full: %d", r.Path.Entries)
	}
	if tool(r, "git").Status != "ok" || tool(r, "node").Status != "missing" {
		t.Errorf("only the first %d entries are searched: git %+v node %+v", maxPathEntries, tool(r, "git"), tool(r, "node"))
	}

	var files []string
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, fmt.Sprintf("/m%d", i))
		files = append(files, fmt.Sprintf("/m%d/git", i))
	}
	s = unixSys("linux", strings.Join(many, ":"), files...)
	s.outs["/m0/git|--version"] = "git version 2.1.0\n"
	if g := tool(collect(s), "git"); len(g.Hits) != maxHitsPerTool {
		t.Errorf("hits capped at %d, got %d", maxHitsPerTool, len(g.Hits))
	}
}

func TestPathWalkTimeout(t *testing.T) {
	old := walkTimeout
	walkTimeout = 50 * time.Millisecond
	defer func() { walkTimeout = old }()

	s := unixSys("linux", "/slow", "/slow/git")
	s.blockStat = make(chan struct{})
	defer close(s.blockStat)
	start := time.Now()
	r := collect(s)
	if time.Since(start) > 3*time.Second {
		t.Fatal("collect must not wait for a hung file system")
	}
	for _, tl := range r.Tools {
		if tl.Status != "not_checked" || tl.Detail != reasonScan || tl.Hits == nil {
			t.Errorf("%s: %+v", tl.Name, tl)
		}
	}
	if r.Path.Entries != 1 {
		t.Errorf("entries are counted without touching the disk: %+v", r.Path)
	}
}

func TestMacShimsAndHomebrew(t *testing.T) {
	s := unixSys("darwin", "/opt/homebrew/bin:/usr/bin", "/opt/homebrew/bin/git", "/usr/bin/git", "/usr/bin/python3")
	s.noDevTools = true
	s.outs["/opt/homebrew/bin/git|--version"] = "git version 2.47.0\n"
	r := collect(s)
	git := tool(r, "git")
	if git.Status != "ok" || classes(git) != ClassHomebrew+","+ClassSystemShim {
		t.Errorf("a Homebrew git runs even without developer tools: %+v", git)
	}
	py := tool(r, "python3")
	if py.Status != "not_checked" || py.Detail != check.ReasonAppleShim || classes(py) != ClassSystemShim {
		t.Errorf("python3 shim must not run without developer tools: %+v", py)
	}
	n := 0
	for _, f := range r.Findings {
		if f.Rule == "macos_clt_missing" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("exactly one macos_clt_missing finding, got %d: %v", n, findingRules(r))
	}
	if hasFinding(r, "duplicate_tool") {
		t.Error("Homebrew git beside the system shim is normal")
	}

	s.noDevTools = false
	s.outs["/usr/bin/python3|--version"] = "Python 3.9.6\n"
	r = collect(s)
	if p := tool(r, "python3"); p.Status != "ok" || p.Version != "3.9.6" {
		t.Errorf("with developer tools the shim runs: %+v", p)
	}
	if hasFinding(r, "macos_clt_missing") {
		t.Error("no finding when developer tools exist")
	}
}

// refusingExec fails the test if anything is resolved or run.
type refusingExec struct{ t *testing.T }

func (e refusingExec) LookPath(file string) (string, error) {
	// Neither a refused file nor a tool the walk did not find may be resolved.
	e.t.Errorf("LookPath(%q): nothing here may be resolved", file)
	return "", exec.ErrNotFound
}
func (e refusingExec) Run(_ context.Context, path string, _, _ []string, _ string) (check.Output, error) {
	e.t.Errorf("Run(%q): a refused program must not be started", path)
	return check.Output{}, nil
}

func TestRefusedToolsAreNeverResolvedOrStarted(t *testing.T) {
	s := fakeSystem{goos: "windows", goarch: "amd64", home: `C:\Users\me`,
		env: map[string]string{"PATH": `C:\Windows\system32;C:\Users\me\AppData\Local\Microsoft\WindowsApps;C:\nodejs`}}.
		withFiles(`C:\Windows\system32\bash.exe`, `C:\Users\me\AppData\Local\Microsoft\WindowsApps\python3.exe`, `C:\nodejs\npm.cmd`)
	r := Collect(context.Background(), s, "v", check.Options{Executor: refusingExec{t}}, Settings{})
	for _, name := range []string{"bash", "python3", "npm"} {
		if got := tool(r, name); got.Status != "not_checked" || got.Detail == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := tool(r, "git"); got.Status != "missing" {
		t.Errorf("git: %+v", got)
	}
}

type unresolvableExec struct{ fakeExec }

func (unresolvableExec) LookPath(string) (string, error) { return "", exec.ErrNotFound }

func TestSeenOnPathButUnresolvableIsBrokenNotMissing(t *testing.T) {
	s := unixSys("linux", "/opt/x", "/opt/x/git")
	r := Collect(context.Background(), s, "v", check.Options{Executor: unresolvableExec{fakeExec{s}}}, Settings{})
	g := tool(r, "git")
	if g.Status != "broken" || !strings.Contains(g.Detail, "could not resolve") || len(g.Hits) != 1 {
		t.Errorf("git: %+v", g)
	}
	if tool(r, "node").Status != "missing" {
		t.Error("a tool the walk did not find stays missing")
	}
}

func TestToolOutputThatIsNotAVersionIsBroken(t *testing.T) {
	s := unixSys("linux", "/bin", "/bin/git", "/bin/node")
	s.outs["/bin/git|--version"] = "hello 42.1.1 from a hijacked tool\n"
	s.outs["/bin/node|--version"] = "no digits here\n"
	r := collect(s)
	if g := tool(r, "git"); g.Status != "broken" || g.Version != "" || !strings.Contains(g.Detail, "unexpected output") {
		t.Errorf("marker mismatch must be broken: %+v", g)
	}
	if n := tool(r, "node"); n.Status != "broken" {
		t.Errorf("no version must be broken: %+v", n)
	}
}

func TestVersionParsing(t *testing.T) {
	for _, c := range []struct{ marker, out, want string }{
		{"git version", "git version 2.46.0.windows.1\n", "2.46.0.windows.1"},
		{"git version", "git version 2.39.5 (Apple Git-154)\n", "2.39.5"},
		{"gh version", "gh version 2.106.0 (2026-11-20)\nhttps://github.com/cli/cli/releases/tag/v2.106.0\n", "2.106.0"},
		{"", "v26.13.1\n", "26.13.1"},
		{"", "11.19.1\n", "11.19.1"},
		{"python", "Python 3.10.11\n", "3.10.11"},
		{"python", "\nPython 2.7.18\n", "2.7.18"},
		{"go version", "go version go1.27.4 windows/amd64\n", "1.27.4"},
		{"docker version", "Docker version 29.0.0, build abc1234\n", "29.0.0"},
		{"bash", "GNU bash, version 5.2.15(1)-release (x86_64-pc-linux-gnu)\n", "5.2.15"},
		{"bash", "Copyright 3.2.1\nGNU bash, version 3.2.57(1)-release\n", "3.2.57"},
	} {
		got, err := versionParser(c.marker)(c.out)
		if err != nil || got != c.want {
			t.Errorf("%q: got %q, %v want %q", c.out, got, err, c.want)
		}
	}
	for _, c := range []struct{ marker, out string }{
		{"git version", "something else 1.2.3"}, {"", "no number"}, {"go version", ""},
	} {
		if _, err := versionParser(c.marker)(c.out); err == nil {
			t.Errorf("%q should not parse", c.out)
		}
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct{ goos, tool, path, want string }{
		{"windows", "bash", `C:\WINDOWS\system32\bash.exe`, ClassWSLLauncher},
		{"windows", "bash", `C:\Windows\Sysnative\bash.exe`, ClassWSLLauncher},
		{"windows", "bash", `C:\Program Files\Git\bin\bash.exe`, ClassGitBash},
		{"windows", "bash", `C:\Program Files\Git\usr\bin\bash.exe`, ClassGitBash},
		{"windows", "bash", `D:\scoop\apps\git\current\bin\bash.exe`, ClassGitBash},
		{"windows", "bash", `C:\msys64\usr\bin\bash.exe`, ClassOther},
		{"windows", "git", `C:\Windows\System32\bash.exe`, ClassSystem}, // the wsl rule is for bash only
		{"windows", "python3", `C:\Users\x\AppData\Local\Microsoft\WindowsApps\python3.exe`, ClassStoreAlias},
		{"windows", "python", `c:/users/x/appdata/local/microsoft/windowsapps/python.exe`, ClassStoreAlias},
		{"windows", "python", `C:\Python310\python.exe`, ClassOther},
		{"windows", "curl", `C:\Windows\System32\curl.exe`, ClassSystem},
		{"darwin", "git", "/usr/bin/git", ClassSystemShim},
		{"darwin", "python3", "/usr/bin/python3", ClassSystemShim},
		{"darwin", "bash", "/bin/bash", ClassSystem},
		{"darwin", "curl", "/usr/bin/curl", ClassSystem},
		{"darwin", "git", "/opt/homebrew/bin/git", ClassHomebrew},
		{"darwin", "git", "/usr/local/bin/git", ClassOther},
		{"linux", "git", "/usr/bin/git", ClassSystem},
		{"linux", "git", "/bin/git", ClassSystem},
		{"linux", "git", "/usr/local/bin/git", ClassOther},
		{"linux", "git", "/home/linuxbrew/.linuxbrew/bin/git", ClassHomebrew},
		{"linux", "git", "/usr/bin/git/../x", ClassSystem},
	} {
		if got := classify(c.goos, c.tool, c.path); got != c.want {
			t.Errorf("classify(%s, %s, %s) = %s, want %s", c.goos, c.tool, c.path, got, c.want)
		}
	}
}

func TestPathHelpers(t *testing.T) {
	if !isAbs("windows", `C:\x`) || !isAbs("windows", `c:/x`) || !isAbs("windows", `\\srv\s`) || !isAbs("windows", `\\?\C:\x`) ||
		isAbs("windows", `C:`) || isAbs("windows", `bin`) || isAbs("windows", `.`) || isAbs("windows", `\x`) {
		t.Error("isAbs windows")
	}
	if !isAbs("linux", "/usr") || isAbs("linux", "usr") || isAbs("linux", ".") {
		t.Error("isAbs unix")
	}
	if !isUNC(`\\srv\share`) || isUNC(`\\?\C:\x`) || isUNC(`\\.\pipe`) || isUNC(`C:\x`) {
		t.Error("isUNC")
	}
	if joinPath("windows", `C:\a\`, "x.exe") != `C:\a\x.exe` || joinPath("linux", "/a/", "x") != "/a/x" {
		t.Error("joinPath")
	}
}

func TestPathsAreRedactedCleanedAndASCIIInText(t *testing.T) {
	s := unixSys("linux", "/home/me/bin:/usr/bin", "/home/me/bin/git", "/home/me/bin/gh")
	s.home = "/home/me"
	s.outs["/home/me/bin/git|--version"] = "git version 2.1.0\n"
	s.outs["/home/me/bin/gh|--version"] = "gh version 2.2.0\n"
	r := collect(s)
	if p := tool(r, "git").Hits[0].Path; p != "~/bin/git" {
		t.Errorf("home must become ~: %q", p)
	}

	win := fakeSystem{goos: "windows", goarch: "amd64", home: `C:\Users\me`, outs: map[string]string{},
		env: map[string]string{}}.withFiles("D:\\tools\\Zo\u00e9\\bin\\git.exe")
	win.env["PATH"] = "D:\\tools\\Zo\u00e9\\bin"
	r = collect(win)
	var buf bytes.Buffer
	if err := RenderText(&buf, r); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < buf.Len(); i++ {
		if c := buf.Bytes()[i]; c > 126 || (c < 32 && c != '\n') {
			t.Fatalf("non-ASCII byte in text output:\n%s", buf.String())
		}
	}
	if !strings.Contains(buf.String(), "D:\\tools\\Zo?\\bin\\git.exe") {
		t.Errorf("non-ASCII must become ?:\n%s", buf.String())
	}
	buf.Reset()
	if err := RenderJSON(&buf, r); err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if back.Tools[1].Hits[0].Path != "D:\\tools\\Zo\u00e9\\bin\\git.exe" {
		t.Errorf("JSON keeps the real characters: %q", back.Tools[1].Hits[0].Path)
	}

	if got := displayPath(fakeSystem{home: "/home/me"}, "/home/mex/bin"); got != "~other/bin" {
		t.Errorf("a longer name that starts with the home path is another account, not home: %q", got)
	}
	if got := displayPath(fakeSystem{home: `C:\Users\Me`}, `c:\users\me\x`); got != `~\x` {
		t.Errorf("case-insensitive home: %q", got)
	}
	if got := displayPath(fakeSystem{}, "a\x1b[31mb\nc"); strings.ContainsAny(got, "\x1b\n") {
		t.Errorf("control characters: %q", got)
	}
	if got := displayText(fakeSystem{home: "/home/me"}, "open /home/me/x: no such file; /HOME/ME/y"); got != "open ~/x: no such file; ~/y" {
		t.Errorf("displayText: %q", got)
	}
}

func TestEveryToolListedAndOrderStable(t *testing.T) {
	r := collect(fakeSystem{goos: "linux", goarch: "amd64"})
	var names []string
	for _, tl := range r.Tools {
		names = append(names, tl.Name)
		// Nothing was skipped, so a missing tool has nothing to apologise for.
		if tl.Status != "missing" || tl.Hits == nil || tl.Detail != "" {
			t.Errorf("%s: %+v", tl.Name, tl)
		}
	}
	if got := strings.Join(names, ","); got != "bash,git,gh,node,npm,python,python3,go,docker" {
		t.Errorf("tools: %s", got)
	}
	if r.Path.Entries != 0 {
		t.Errorf("path: %+v", r.Path)
	}
	for _, name := range names {
		if name == "py" {
			t.Error("py can install Python; it must never be probed")
		}
	}
}

func TestHostFindsGo(t *testing.T) {
	// The real PATH walk and the real runner, on every CI OS: `go test` runs
	// with go on PATH.
	r := Collect(context.Background(), Host{}, "t", check.Options{}, Settings{})
	g := tool(r, "go")
	if g.Status != "ok" || !strings.HasPrefix(g.Version, "1.") || len(g.Hits) == 0 || g.Hits[0].Order != 1 || g.Hits[0].Class == "" {
		t.Fatalf("go: %+v", g)
	}
	if r.Path.Entries == 0 {
		t.Error("PATH entries")
	}
}

func TestToolNotFoundByTheWalkIsNeverResolvedByTheRunner(t *testing.T) {
	// /usr/bin is entry 601: beyond the cap, so the walk never looks there. The
	// runner must not look again (it would search entries the walk skipped on
	// purpose, such as an offline share).
	var dirs []string
	for i := 0; i < 600; i++ {
		dirs = append(dirs, fmt.Sprintf("/nope%d", i))
	}
	s := unixSys("linux", strings.Join(dirs, ":")+":/usr/bin", "/usr/bin/git")
	r := Collect(context.Background(), s, "v", check.Options{Executor: refusingExec{t}}, Settings{})
	g := tool(r, "git")
	if g.Status != "missing" || !strings.Contains(g.Detail, "some entries are not searched") {
		t.Errorf("git: %+v", g)
	}

	// An unreachable network entry is skipped, and says so for the tools it hides.
	s = fakeSystem{goos: "windows", goarch: "amd64", env: map[string]string{"PATH": `\\server\share;C:\x`}}.withFiles(`\\server\share\git.exe`)
	r = Collect(context.Background(), s, "v", check.Options{Executor: refusingExec{t}}, Settings{})
	if g := tool(r, "git"); g.Status != "missing" || g.Detail == "" {
		t.Errorf("git behind a network entry: %+v", g)
	}
}

func TestOtherUsersHomeIsHidden(t *testing.T) {
	sys := fakeSystem{home: `C:\Users\me`}
	for in, want := range map[string]string{
		`C:\Users\me\bin\x.exe`:              `~\bin\x.exe`,
		`C:\Users\Zoe\bin\x.exe`:             `~other\bin\x.exe`,
		`d:\users\zoe\bin\x.exe`:             `~other\bin\x.exe`,
		`C:\Users\Public\bin\x.exe`:          `C:\Users\Public\bin\x.exe`,
		`C:\Users\Default\x.exe`:             `C:\Users\Default\x.exe`,
		`C:\Program Files\Git\git.exe`:       `C:\Program Files\Git\git.exe`,
		"/home/zoe/bin/git":                  "~other/bin/git",
		"/Users/zoe/bin/git":                 "~other/bin/git",
		"/Users/Shared/bin/git":              "/Users/Shared/bin/git",
		"/home/linuxbrew/.linuxbrew/bin/git": "/home/linuxbrew/.linuxbrew/bin/git",
		"/usr/local/bin/git":                 "/usr/local/bin/git",
	} {
		if got := displayPath(sys, in); got != want {
			t.Errorf("displayPath(%q) = %q, want %q", in, got, want)
		}
	}
	// Classification still sees the real path.
	if classify("windows", "python3", `C:\Users\Zoe\AppData\Local\Microsoft\WindowsApps\python3.exe`) != ClassStoreAlias {
		t.Error("classify must use the raw path")
	}
}

func TestMissingToolsHaveNoTrailingSpacesAndPathUnsetIsSaid(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderText(&buf, collect(fakeSystem{goos: "linux", goarch: "amd64"})); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, line := range strings.Split(out, "\n") {
		if line != strings.TrimRight(line, " ") {
			t.Errorf("trailing spaces: %q", line)
		}
	}
	if !strings.Contains(out, "PATH       empty or not set") {
		t.Errorf("unset PATH:\n%s", out)
	}
}

func TestRenderTextToolStatuses(t *testing.T) {
	r := Report{
		OS: OS{Name: "linux", ArchBinary: "amd64"},
		Tools: []Tool{
			{Name: "git", Status: "broken", Detail: "exited with code 2: boom", Hits: []Hit{{Order: 1, Class: ClassOther, Path: "/a/git"}}},
			{Name: "node", Status: "timed_out", Detail: "no answer within 5s", Hits: []Hit{{Order: 1, Class: ClassOther, Path: "/a/node"}}},
			{Name: "go", Status: "ok", Version: "1.2.3", Duplicate: true, Hits: []Hit{
				{Order: 1, Class: ClassOther, Path: "/1/go"}, {Order: 2, Class: ClassOther, Path: "/2/go"},
				{Order: 3, Class: ClassOther, Path: "/3/go"}, {Order: 4, Class: ClassOther, Path: "/4/go"},
				{Order: 5, Class: ClassOther, Path: "/5/go"}, {Order: 6, Class: ClassOther, Path: "/6/go"},
			}},
		},
		Privileges: Privileges{Elevated: b(true)},
	}
	var buf bytes.Buffer
	if err := RenderText(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"broken", "exited with code 2: boom", "timed out", "no answer within 5s",
		"also: /2/go", "also: /4/go", "... and 2 more", "Elevated   yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "/5/go") || strings.Contains(out, "/6/go") {
		t.Errorf("hits beyond the first four are summarised:\n%s", out)
	}
}

func TestFindGitBashLocations(t *testing.T) {
	cases := []struct {
		name  string
		env   map[string]string
		files []string
		want  string
	}{
		{"x86", map[string]string{"ProgramFiles(x86)": `C:\Program Files (x86)`}, []string{`C:\Program Files (x86)\Git\bin\bash.exe`}, `C:\Program Files (x86)\Git\bin\bash.exe`},
		{"w6432", map[string]string{"ProgramW6432": `C:\PF`}, []string{`C:\PF\Git\bin\bash.exe`}, `C:\PF\Git\bin\bash.exe`},
		{"per user", map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local`}, []string{`C:\Users\me\AppData\Local\Programs\Git\bin\bash.exe`}, `~\AppData\Local\Programs\Git\bin\bash.exe`},
		{"first wins", map[string]string{"ProgramFiles": `C:\A`, "ProgramW6432": `C:\B`}, []string{`C:\A\Git\bin\bash.exe`, `C:\B\Git\bin\bash.exe`}, `C:\A\Git\bin\bash.exe`},
		{"none", map[string]string{"ProgramFiles": `C:\A`}, nil, ""},
		{"directory is not a file", map[string]string{"ProgramFiles": `C:\A`}, nil, ""},
	}
	for _, c := range cases {
		s := fakeSystem{goos: "windows", goarch: "amd64", home: `C:\Users\me`, env: c.env}.withFiles(c.files...)
		if c.name == "directory is not a file" {
			s.stat[`c:\a\git\bin\bash.exe`] = FileState{Exists: true, Dir: true}
		}
		if got := findGitBash(s); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestPathExtParsing(t *testing.T) {
	s := fakeSystem{env: map[string]string{"PATHEXT": "exe; .CMD ;;  ;.Bat"}}
	if got := strings.Join(pathExts(s), ","); got != ".exe,.cmd,.bat" {
		t.Errorf("got %q", got)
	}
	s = fakeSystem{env: map[string]string{"PATHEXT": ".a;.b;.c;.d;.e;.f;.g;.h;.i;.j"}}
	if got := pathExts(s); len(got) != 8 {
		t.Errorf("cap at 8, got %v", got)
	}
	if got := strings.Join(pathExts(fakeSystem{}), ","); got != ".com,.exe,.bat,.cmd" {
		t.Errorf("default %q", got)
	}
}

func TestStripControlAndWindowsDistroEdges(t *testing.T) {
	if got := stripControl("a\xffb\x00c\x7fd", 10); got != "abcd" {
		t.Errorf("invalid UTF-8 and control characters: %q", got)
	}
	if got := stripControl(strings.Repeat("x", 500), 300); len(got) != 300 {
		t.Errorf("cap: %d", len(got))
	}
	if windowsDistro(11, 30000, true) != "Windows" || windowsDistro(5, 2600, true) != "" {
		t.Error("windowsDistro edges")
	}
}

func TestTextShowsWhyAToolIsMissingWhenEntriesWereSkipped(t *testing.T) {
	s := fakeSystem{goos: "windows", goarch: "amd64", env: map[string]string{"PATH": `\\server\share;C:\x`}}
	var buf bytes.Buffer
	if err := RenderText(&buf, collect(s)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "not found in the searched PATH entries; some entries are not searched") {
		t.Errorf("the reason must be visible in text output:\n%s", buf.String())
	}
}
