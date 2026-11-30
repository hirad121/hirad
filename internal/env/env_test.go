package env

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/hirad121/hirad/internal/check"
)

type fakeSystem struct {
	goos, goarch string
	env          map[string]string
	files        map[string]string
	exists       map[string]bool
	native       Native

	stat       map[string]FileState  // keys lower-cased on Windows
	ids        map[string]string     // path -> file identity; default is the path itself
	outs       map[string]string     // "<path>|<args>" -> stdout of a version probe
	res        map[string]fakeResult // "<path>|<args>" -> full result (stderr, exit code)
	cwd        string
	home       string
	noDevTools bool
	statCalls  *[]string
	envSeen    *envLog       // every env entry handed to a process
	blockStat  chan struct{} // when set, Stat blocks until it is closed
}

func (f fakeSystem) GOOS() string           { return f.goos }
func (f fakeSystem) GOARCH() string         { return f.goarch }
func (f fakeSystem) Getenv(k string) string { return f.env[k] }
func (f fakeSystem) Exists(p string) bool   { return f.exists[p] }
func (f fakeSystem) Native() Native         { return f.native }
func (f fakeSystem) HomeDir() string        { return f.home }
func (f fakeSystem) Getwd() (string, error) {
	if f.cwd == "" {
		return "", errors.New("no cwd")
	}
	return f.cwd, nil
}
func (f fakeSystem) DevToolsInstalled() bool { return !f.noDevTools }

func (f fakeSystem) key(p string) string {
	if f.goos == "windows" {
		return strings.ToLower(p)
	}
	return p
}

func (f fakeSystem) Stat(p string) FileState {
	if f.blockStat != nil {
		<-f.blockStat
	}
	if f.statCalls != nil {
		*f.statCalls = append(*f.statCalls, p)
	}
	return f.stat[f.key(p)]
}

func (f fakeSystem) SameFile(a, b string) bool {
	id := func(p string) string {
		if v, ok := f.ids[f.key(p)]; ok {
			return v
		}
		return f.key(p)
	}
	return id(a) == id(b)
}

// withFiles marks paths as runnable files.
func (f fakeSystem) withFiles(paths ...string) fakeSystem {
	st := map[string]FileState{}
	for k, v := range f.stat {
		st[k] = v
	}
	for _, p := range paths {
		st[f.key(p)] = FileState{Exists: true, Executable: true}
	}
	f.stat = st
	return f
}

// fakeExec answers version probes from fakeSystem.outs; anything unscripted is
// an error, which proves a program was (not) started.
type fakeExec struct{ s fakeSystem }

func (e fakeExec) LookPath(file string) (string, error) {
	if st := e.s.stat[e.s.key(file)]; st.Exists {
		return file, nil
	}
	return "", exec.ErrNotFound
}

// envLog collects environments from probes that run in parallel.
type envLog struct {
	mu   sync.Mutex
	vals []string
}

func (l *envLog) add(env []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.vals = append(l.vals, env...)
}

func (l *envLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.vals...)
}

// fakeResult is a scripted process result.
type fakeResult struct {
	stdout, stderr string
	code           int
}

// codeErr is a process that exited with a code.
type codeErr struct{ code int }

func (e codeErr) Error() string { return fmt.Sprintf("exit status %d", e.code) }
func (e codeErr) ExitCode() int { return e.code }

func (e fakeExec) Run(_ context.Context, path string, args, env []string, _ string) (check.Output, error) {
	key := path + "|" + strings.Join(args, " ")
	if e.s.envSeen != nil {
		e.s.envSeen.add(env)
	}
	if r, ok := e.s.res[key]; ok {
		out := check.Output{Stdout: r.stdout, Stderr: r.stderr, ExitCode: r.code}
		if r.code != 0 {
			return out, codeErr{r.code}
		}
		return out, nil
	}
	if out, ok := e.s.outs[key]; ok {
		return check.Output{Stdout: out}, nil
	}
	return check.Output{}, fmt.Errorf("unscripted command %q", key)
}

// hermetic keeps the real environment out of the fake processes: a test must
// not pass because the machine running it happens to set a variable.
func hermetic(s fakeSystem) check.Options {
	return check.Options{Executor: fakeExec{s}, Env: []string{"PATH=/fake"}}
}

func collectV(s fakeSystem, version string) Report {
	return Collect(context.Background(), s, version, hermetic(s), Settings{})
}

func collectOnline(s fakeSystem) Report {
	return Collect(context.Background(), s, "v", hermetic(s), Settings{Online: true})
}

func collect(s fakeSystem) Report { return collectV(s, "v") }
func (f fakeSystem) ReadFile(p string) ([]byte, error) {
	if s, ok := f.files[p]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("not found")
}

func b(v bool) *bool { return &v }

func findingRules(r Report) []string {
	var rules []string
	for _, f := range r.Findings {
		rules = append(rules, f.Rule)
	}
	return rules
}

func hasRule(r Report, rule string) bool {
	for _, x := range findingRules(r) {
		if x == rule {
			return true
		}
	}
	return false
}

func sev(r Report, rule string) string {
	for _, f := range r.Findings {
		if f.Rule == rule {
			return f.Severity
		}
	}
	return ""
}

func win(machine string, goarch string) fakeSystem {
	return fakeSystem{
		goos: "windows", goarch: goarch,
		env: map[string]string{"WT_SESSION": "x"},
		native: Native{
			OSVersion: "10.0.26200", Distro: "Windows 11", Machine: machine,
			ParentProcess: "powershell.exe", Elevated: b(false), CodePage: 437,
		},
	}
}

func TestWindowsNative(t *testing.T) {
	r := collect(win("amd64", "amd64"))
	if r.OS.Name != "windows" || r.OS.Distro != "Windows 11" || r.OS.Version != "10.0.26200" {
		t.Errorf("os: %+v", r.OS)
	}
	if r.OS.ArchBinary != "amd64" || r.OS.ArchMachine != "amd64" || r.OS.Translated == nil || *r.OS.Translated {
		t.Errorf("arch: %+v", r.OS)
	}
	if r.OS.WSL == nil || *r.OS.WSL || r.OS.Container != nil {
		t.Errorf("wsl/container: %+v", r.OS)
	}
	if r.Shell.Kind != "powershell" || r.Shell.ParentProcess != "powershell.exe" || r.Shell.Terminal != "windows-terminal" || r.Shell.LoginShell != "" {
		t.Errorf("shell: %+v", r.Shell)
	}
	if r.Console.Encoding != "cp437" || r.Console.UTF8 == nil || *r.Console.UTF8 {
		t.Errorf("console: %+v", r.Console)
	}
	if r.Privileges.Elevated == nil || *r.Privileges.Elevated {
		t.Errorf("elevated: %+v", r.Privileges)
	}
	for _, want := range []string{"powershell_5_1", "console_not_utf8"} {
		if !hasRule(r, want) {
			t.Errorf("missing finding %s: %v", want, findingRules(r))
		}
	}
	if hasRule(r, "shell_elevated") || hasRule(r, "emulated_binary") {
		t.Errorf("unexpected findings: %v", findingRules(r))
	}
}

func TestWindowsX64EmulatedOnArm(t *testing.T) {
	r := collect(win("arm64", "amd64"))
	if r.OS.Translated == nil || !*r.OS.Translated || r.OS.ArchMachine != "arm64" {
		t.Fatalf("os: %+v", r.OS)
	}
	if sev(r, "emulated_binary") != SeverityReview {
		t.Errorf("findings: %v", findingRules(r))
	}
}

func TestJSONKeepsHTMLCharactersReadable(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, collect(win("amd64", "amd64"))); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "'>' writes UTF-16") || strings.Contains(out, `\u003e`) {
		t.Errorf("HTML escaping is on:\n%s", out)
	}
}

func TestConsoleHintIsPlatformSpecific(t *testing.T) {
	hint := func(r Report) string {
		for _, f := range r.Findings {
			if f.Rule == "console_not_utf8" {
				return f.Hint
			}
		}
		return ""
	}
	if h := hint(collect(win("amd64", "amd64"))); !strings.Contains(h, "chcp 65001") {
		t.Errorf("windows hint: %q", h)
	}
	s := linux()
	s.env = map[string]string{"LANG": "C"}
	if h := hint(collect(s)); !strings.Contains(h, "LC_ALL") || strings.Contains(h, "chcp") {
		t.Errorf("unix hint: %q", h)
	}
}

func TestWindowsNativeArm64(t *testing.T) {
	r := collect(win("arm64", "arm64"))
	if hasRule(r, "emulated_binary") {
		t.Errorf("native arm64 must not be flagged: %v", findingRules(r))
	}
}

func TestWindowsPwshUTF8Elevated(t *testing.T) {
	s := win("amd64", "amd64")
	s.native.ParentProcess, s.native.CodePage, s.native.Elevated = "pwsh.exe", 65001, b(true)
	r := collect(s)
	if r.Shell.Kind != "pwsh" || hasRule(r, "powershell_5_1") || hasRule(r, "console_not_utf8") {
		t.Errorf("shell %+v findings %v", r.Shell, findingRules(r))
	}
	if sev(r, "shell_elevated") != SeverityReview {
		t.Errorf("findings: %v", findingRules(r))
	}
}

func TestWindowsIgnoresShellVariable(t *testing.T) {
	// Git Bash sets SHELL on Windows; it is not a login shell there.
	s := win("amd64", "amd64")
	s.env["SHELL"] = "/usr/bin/bash"
	if got := collect(s).Shell.LoginShell; got != "" {
		t.Errorf("login_shell on Windows: %q", got)
	}
}

func TestWindowsUnknownEverything(t *testing.T) {
	r := collect(fakeSystem{goos: "windows", goarch: "amd64"})
	if r.OS.Version != "" || r.OS.ArchMachine != "" || r.OS.Translated != nil || r.Shell.Kind != "" || r.Console.Encoding != "" || r.Console.UTF8 != nil || r.Privileges.Elevated != nil {
		t.Errorf("unknown must stay empty: %+v", r)
	}
	if len(r.Findings) != 0 {
		t.Errorf("no facts, no findings: %v", findingRules(r))
	}
}

func linux() fakeSystem {
	return fakeSystem{
		goos: "linux", goarch: "arm64",
		env:   map[string]string{"SHELL": "/bin/bash", "LANG": "C.UTF-8"},
		files: map[string]string{"/etc/os-release": "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.5 LTS\"\n"},
		native: Native{
			OSVersion: "6.18.44", Machine: "arm64", ParentProcess: "bash", Elevated: b(false),
		},
	}
}

func TestLinuxPlain(t *testing.T) {
	r := collect(linux())
	if r.OS.Distro != "Ubuntu 24.04.5 LTS" || r.OS.Version != "6.18.44" {
		t.Errorf("os: %+v", r.OS)
	}
	if r.OS.WSL == nil || *r.OS.WSL || r.OS.Container == nil || *r.OS.Container {
		t.Errorf("wsl/container: %+v", r.OS)
	}
	if r.Shell.Kind != "bash" || r.Shell.LoginShell != "bash" {
		t.Errorf("shell: %+v", r.Shell)
	}
	if r.Console.Encoding != "utf-8" || r.Console.UTF8 == nil || !*r.Console.UTF8 {
		t.Errorf("console: %+v", r.Console)
	}
	if len(r.Findings) != 0 {
		t.Errorf("findings: %v", findingRules(r))
	}
}

func TestLinuxWSLByEnvAndByProcVersion(t *testing.T) {
	s := linux()
	s.env["WSL_DISTRO_NAME"] = "Ubuntu"
	if r := collect(s); r.OS.WSL == nil || !*r.OS.WSL || !hasRule(r, "inside_wsl") {
		t.Errorf("env: %+v %v", r.OS, findingRules(r))
	}
	s = linux()
	s.files["/proc/version"] = "Linux version 5.15.0-microsoft-standard-WSL2"
	if r := collect(s); r.OS.WSL == nil || !*r.OS.WSL {
		t.Errorf("proc/version: %+v", r.OS)
	}
	// WSLENV alone exists on Windows hosts with WSL installed and proves nothing.
	s = linux()
	s.env["WSLENV"] = "PATH/l"
	if r := collect(s); *r.OS.WSL {
		t.Error("WSLENV alone must not mean WSL")
	}
	s = linux()
	s.files["/proc/version"] = "Linux version 6.8.0-generic (buildd) (gcc)"
	if r := collect(s); *r.OS.WSL {
		t.Error("plain Linux /proc/version must not mean WSL")
	}
}

func TestLinuxContainerSignals(t *testing.T) {
	for name, mod := range map[string]func(*fakeSystem){
		"dockerenv":     func(s *fakeSystem) { s.exists = map[string]bool{"/.dockerenv": true} },
		"containerenv":  func(s *fakeSystem) { s.exists = map[string]bool{"/run/.containerenv": true} },
		"container var": func(s *fakeSystem) { s.env["container"] = "podman" },
		"kubernetes":    func(s *fakeSystem) { s.env["KUBERNETES_SERVICE_HOST"] = "10.0.0.1" },
	} {
		s := linux()
		mod(&s)
		if r := collect(s); r.OS.Container == nil || !*r.OS.Container {
			t.Errorf("%s: not detected", name)
		}
	}
}

func TestLinuxRootSeverity(t *testing.T) {
	s := linux()
	s.native.Elevated = b(true)
	r := collect(s)
	if sev(r, "shell_elevated") != SeverityReview || !strings.Contains(r.Findings[0].Message, "root") {
		t.Errorf("root on a host: %+v", r.Findings)
	}
	s.exists = map[string]bool{"/.dockerenv": true}
	if sev(collect(s), "shell_elevated") != SeverityInfo {
		t.Error("root in a container is normal: info")
	}
}

func TestLinuxLocaleVariants(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "C"}, "utf-8"},
		{map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, "other"}, // LC_ALL wins
		{map[string]string{"LANG": "C.utf8"}, "utf-8"},
		{map[string]string{"LC_CTYPE": "de_DE.ISO-8859-1"}, "other"},
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		s := linux()
		s.env = c.env
		if got := collect(s).Console.Encoding; got != c.want {
			t.Errorf("%v: got %q want %q", c.env, got, c.want)
		}
	}
	s := linux()
	s.env = map[string]string{"LANG": "C"}
	if !hasRule(collect(s), "console_not_utf8") {
		t.Error("non-UTF-8 locale should be reported")
	}
}

func TestDarwinNativeAndRosetta(t *testing.T) {
	native := fakeSystem{
		goos: "darwin", goarch: "arm64",
		env:    map[string]string{"SHELL": "/bin/zsh", "TERM_PROGRAM": "Apple_Terminal", "LANG": "en_US.UTF-8"},
		native: Native{OSVersion: "15.1", Distro: "macOS", Machine: "arm64", ParentProcess: "zsh", Elevated: b(false)},
	}
	r := collect(native)
	if r.OS.Distro != "macOS" || r.OS.Translated == nil || *r.OS.Translated || r.Shell.Terminal != "apple-terminal" || r.Shell.LoginShell != "zsh" {
		t.Errorf("native: %+v %+v", r.OS, r.Shell)
	}
	if r.OS.WSL == nil || *r.OS.WSL || r.OS.Container != nil {
		t.Errorf("wsl/container: %+v", r.OS)
	}
	if len(r.Findings) != 0 {
		t.Errorf("findings: %v", findingRules(r))
	}

	rosetta := native
	rosetta.goarch = "amd64"
	rosetta.native.Machine = darwinMachine("amd64", true)
	r = collect(rosetta)
	if r.OS.Translated == nil || !*r.OS.Translated || !hasRule(r, "emulated_binary") {
		t.Errorf("rosetta: %+v %v", r.OS, findingRules(r))
	}
}

func TestEmulatedRule(t *testing.T) {
	for _, c := range []struct {
		binary, machine string
		want            bool
	}{
		{"amd64", "amd64", false}, {"arm64", "arm64", false},
		{"amd64", "arm64", true}, // Rosetta, Windows x64 on ARM
		{"386", "arm64", true},   // x86 emulated on Windows ARM
		{"386", "amd64", false},  // 32-bit compatibility mode
		{"arm", "arm64", false},  // 32-bit compatibility mode
		{"arm64", "amd64", true}, // cannot happen, but would be a mismatch
	} {
		if got := emulated(c.binary, c.machine); got != c.want {
			t.Errorf("emulated(%s, %s) = %v, want %v", c.binary, c.machine, got, c.want)
		}
	}
}

func TestLoginShellDashPrefix(t *testing.T) {
	// macOS ps shows a login shell as "-zsh".
	s := goldenSystem()
	s.native.ParentProcess = "-zsh"
	r := collect(s)
	if r.Shell.Kind != "zsh" || r.Shell.ParentProcess != "zsh" {
		t.Errorf("shell: %+v", r.Shell)
	}
}

func TestDarwinMachine(t *testing.T) {
	for _, c := range []struct {
		goarch     string
		translated bool
		want       string
	}{{"arm64", false, "arm64"}, {"amd64", true, "arm64"}, {"amd64", false, "amd64"}, {"386", false, ""}} {
		if got := darwinMachine(c.goarch, c.translated); got != c.want {
			t.Errorf("%v: got %q want %q", c, got, c.want)
		}
	}
}

func TestShellKind(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "powershell.exe": "powershell", "PowerShell.EXE": "powershell", "pwsh": "pwsh", "cmd.exe": "cmd",
		"bash": "bash", "zsh": "zsh", "fish": "fish", "sh": "sh", "dash": "dash", "nu": "nu", "nushell": "nu",
		"node": "other", "agentd": "other", "Code.exe": "other",
	} {
		if got := shellKind(in); got != want {
			t.Errorf("shellKind(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTerminalIsAllowlisted(t *testing.T) {
	s := fakeSystem{env: map[string]string{"TERM_PROGRAM": "SecretCompanyTerm"}}
	if got := terminal(s); got != "other" {
		t.Errorf("unknown TERM_PROGRAM must not be echoed, got %q", got)
	}
	s = fakeSystem{env: map[string]string{"TERM_PROGRAM": "vscode", "WT_SESSION": "x"}}
	if got := terminal(s); got != "vscode" {
		t.Errorf("got %q", got)
	}
	if got := terminal(fakeSystem{}); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestHostileValuesAreCleaned(t *testing.T) {
	s := linux()
	s.native.OSVersion = "6.1\x1b[31m.0"
	s.native.ParentProcess = "\u0434\u0430"
	s.files["/etc/os-release"] = "PRETTY_NAME=\"Evil\x1b[2J" + strings.Repeat("A", 500) + "\"\n"
	r := collect(s)
	if strings.ContainsRune(r.OS.Version, 0x1b) || strings.ContainsRune(r.OS.Distro, 0x1b) {
		t.Errorf("control characters survived: %q %q", r.OS.Version, r.OS.Distro)
	}
	if len(r.OS.Distro) > 64 {
		t.Errorf("distro not capped: %d", len(r.OS.Distro))
	}
	if r.Shell.ParentProcess != "other" || r.Shell.Kind != "other" {
		t.Errorf("non-ASCII process name: %+v", r.Shell)
	}
}

func TestParseOSRelease(t *testing.T) {
	cases := map[string]string{
		"PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nNAME=\"Debian\"": "Debian GNU/Linux 12 (bookworm)",
		"NAME='Alpine Linux'\nID=alpine":                                  "Alpine Linux",
		"NAME=Arch":                                                       "Arch",
		"ID=x\n# comment\nVERSION=1":                                      "",
		"":                                                                "",
	}
	for in, want := range cases {
		if got := parseOSRelease(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestPureMappings(t *testing.T) {
	for m, want := range map[uint16]string{0x8664: "amd64", 0xAA64: "arm64", 0x014c: "386", 0x01c4: "arm", 0: "", 0x1234: ""} {
		if got := windowsMachineName(m); got != want {
			t.Errorf("windowsMachineName(%#x) = %q, want %q", m, got, want)
		}
	}
	for m, want := range map[string]string{"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64", "i686": "386", "armv7l": "arm", "riscv64": ""} {
		if got := unameMachineName(m); got != want {
			t.Errorf("unameMachineName(%q) = %q, want %q", m, got, want)
		}
	}
	for _, c := range []struct {
		major, build uint32
		workstation  bool
		want         string
	}{
		{10, 26200, true, "Windows 11"}, {10, 26100, true, "Windows 11"}, {10, 22000, true, "Windows 11"},
		{10, 19045, true, "Windows 10"}, {6, 9600, true, ""},
		// The same build 26100 is Windows Server 2025 on a server (the CI runner).
		{10, 26100, false, "Windows Server 2025"}, {10, 20348, false, "Windows Server 2022"},
		{10, 17763, false, "Windows Server 2019"}, {10, 14393, false, "Windows Server 2016"}, {6, 9600, false, "Windows Server"},
	} {
		if got := windowsDistro(c.major, c.build, c.workstation); got != c.want {
			t.Errorf("windowsDistro(%d, %d, %v) = %q, want %q", c.major, c.build, c.workstation, got, c.want)
		}
	}
	if got := windowsVersionString(10, 0, 26200); got != "10.0.26200" {
		t.Error(got)
	}
	if baseName(`C:\Windows\System32\cmd.exe`) != "cmd.exe" || baseName("/bin/zsh") != "zsh" || baseName("") != "" {
		t.Error("baseName")
	}
	if codePageName(0) != "" || codePageName(65001) != "utf-8" || codePageName(437) != "cp437" {
		t.Error("codePageName")
	}
}

// The golden text is the draft contract for schema_version 1 (not frozen yet,
// see SchemaVersion). Change it together with the code on purpose.
const goldenJSON = `{
  "schema_version": 1,
  "command": "env",
  "tool_version": "1.2.3",
  "redacted": false,
  "online": false,
  "fail_on": "",
  "ok": true,
  "os": {
    "name": "darwin",
    "version": "15.1",
    "distro": "macOS",
    "arch_binary": "arm64",
    "arch_machine": "arm64",
    "translated": false,
    "wsl": false,
    "container": null
  },
  "shell": {
    "kind": "zsh",
    "parent_process": "zsh",
    "login_shell": "zsh",
    "terminal": "apple-terminal"
  },
  "console": {
    "encoding": "utf-8",
    "utf8": true
  },
  "privileges": {
    "elevated": false
  },
  "path": {
    "entries": 2,
    "empty_entries": 0,
    "relative_entries": 0,
    "network_entries": 0,
    "git_bash": ""
  },
  "tools": [
    {
      "name": "bash",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "git",
      "status": "ok",
      "version": "2.47.0",
      "detail": "",
      "duplicate": true,
      "hits": [
        {
          "order": 1,
          "class": "homebrew",
          "path": "/opt/homebrew/bin/git"
        },
        {
          "order": 2,
          "class": "system_shim",
          "path": "/usr/bin/git"
        }
      ]
    },
    {
      "name": "gh",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "node",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "npm",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "python",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "python3",
      "status": "ok",
      "version": "3.9.6",
      "detail": "",
      "duplicate": false,
      "hits": [
        {
          "order": 1,
          "class": "system_shim",
          "path": "/usr/bin/python3"
        }
      ]
    },
    {
      "name": "go",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    },
    {
      "name": "docker",
      "status": "missing",
      "version": "",
      "detail": "",
      "duplicate": false,
      "hits": []
    }
  ],
  "cwd": {
    "class": "normal"
  },
  "git": {
    "status": "ok",
    "detail": "",
    "in_repo": true,
    "dubious_ownership": false,
    "identity": {
      "name": "Ada Example",
      "name_scope": "global",
      "email_class": "github_noreply",
      "email_scope": "global"
    },
    "identity_env": [],
    "autocrlf": "input",
    "eol": "",
    "gitattributes": true
  },
  "gh": {
    "token_env_vars": [],
    "auth": {
      "status": "not_checked",
      "detail": "needs --online (asks GitHub to check the login)",
      "host": "",
      "login": "",
      "token_source": "",
      "scopes": [],
      "powerful_scopes": []
    }
  },
  "findings": []
}
`

func goldenSystem() fakeSystem {
	s := fakeSystem{
		goos: "darwin", goarch: "arm64",
		env: map[string]string{
			"SHELL": "/bin/zsh", "TERM_PROGRAM": "Apple_Terminal", "LANG": "en_US.UTF-8",
			"PATH": "/opt/homebrew/bin:/usr/bin",
		},
		native: Native{OSVersion: "15.1", Distro: "macOS", Machine: "arm64", ParentProcess: "zsh", Elevated: b(false)},
		outs: map[string]string{
			"/opt/homebrew/bin/git|--version": "git version 2.47.0\n",
			"/usr/bin/python3|--version":      "Python 3.9.6\n",
		},
		cwd: "/Users/me/dev/proj", home: "/Users/me",
		res: map[string]fakeResult{
			"/opt/homebrew/bin/git|-C /Users/me/dev/proj rev-parse --show-toplevel": {stdout: "/Users/me/dev/proj\n"},
			"/opt/homebrew/bin/git|-C /Users/me/dev/proj config --show-scope --show-origin -z --get-regexp " + gitConfigKeys: {
				stdout: rec("global", "file:/Users/me/.gitconfig", "user.name", "Ada Example") +
					rec("global", "file:/Users/me/.gitconfig", "user.email", "1+ada@users.noreply.github.com") +
					rec("local", "file:.git/config", "core.autocrlf", "input"),
			},
		},
	}
	return s.withFiles("/opt/homebrew/bin/git", "/usr/bin/git", "/usr/bin/python3", "/Users/me/dev/proj/.gitattributes")
}

func TestRenderJSONGolden(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, collectV(goldenSystem(), "1.2.3")); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != goldenJSON {
		t.Errorf("JSON changed:\n%s\nwant:\n%s", got, goldenJSON)
	}
}

func TestRenderJSONRealHostIsValidAndHasNoNullFindings(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, Collect(context.Background(), Host{}, "dev", check.Options{}, Settings{})); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Findings []Finding `json:"findings"`
		OS       OS        `json:"os"`
	}
	if err := json.Unmarshal(buf.Bytes(), &v); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if v.Findings == nil || v.OS.Name == "" || v.OS.ArchBinary == "" {
		t.Errorf("real host: %+v\n%s", v, buf.String())
	}
}

func TestRenderTextIsASCII(t *testing.T) {
	for _, s := range []fakeSystem{win("arm64", "amd64"), linux(), goldenSystem(), {goos: "windows", goarch: "amd64"}} {
		var buf bytes.Buffer
		if err := RenderText(&buf, collect(s)); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for i := 0; i < len(out); i++ {
			if out[i] > 126 || (out[i] < 32 && out[i] != '\n') {
				t.Fatalf("non-ASCII byte %#x in output:\n%s", out[i], out)
			}
		}
		if !strings.Contains(out, "hirad env") {
			t.Errorf("no header:\n%s", out)
		}
	}
}

func TestRenderTextContent(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderText(&buf, collect(win("arm64", "amd64"))); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"Windows 11, version 10.0.26200", "amd64 build, arm64 machine", "powershell (parent process: powershell.exe)", "windows-terminal", "cp437", "Elevated   no", "WSL        no", "runs emulated on an arm64 machine", "fix:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Container") {
		t.Errorf("container line only on Linux:\n%s", out)
	}

	buf.Reset()
	if err := RenderText(&buf, collect(fakeSystem{goos: "windows", goarch: "amd64"})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "unknown") || !strings.Contains(buf.String(), "Findings: none") {
		t.Errorf("unknowns:\n%s", buf.String())
	}
}
