package env

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hirad121/hirad/internal/check"
)

// Tool is one program looked up on PATH. Only the first hit is run for a
// version; the others are reported so a duplicate install is visible.
type Tool struct {
	Name      string `json:"name"`
	Status    string `json:"status"` // ok, missing, broken, timed_out, not_checked
	Version   string `json:"version"`
	Detail    string `json:"detail"`    // why the version is unknown (empty when ok or missing)
	Duplicate bool   `json:"duplicate"` // found in two or more installations
	Hits      []Hit  `json:"hits"`
	fromTool  bool   // Detail is text the tool printed (redaction hides it)
}

// Hit is one copy of a tool on PATH, in PATH order.
type Hit struct {
	Order int    `json:"order"` // 1 is the one that runs
	Class string `json:"class"`
	Path  string `json:"path"` // home replaced by ~, control characters removed
	root  string // installation, so entry points of one install count once
	raw   string // the real path (Path has the home redacted); used to run the tool
}

// PathInfo describes PATH itself.
type PathInfo struct {
	Entries         int    `json:"entries"`          // directories in PATH, including skipped ones
	EmptyEntries    int    `json:"empty_entries"`    // empty entries (often a stray semicolon), never searched
	RelativeEntries int    `json:"relative_entries"` // relative entries such as ".", never searched
	NetworkEntries  int    `json:"network_entries"`  // UNC entries, never searched
	GitBash         string `json:"git_bash"`         // Git Bash at a well-known Windows location, if present
}

type toolSpec struct {
	name    string
	args    []string
	timeout time.Duration
	marker  string // lower-case text the version line must contain; "" for none
}

// Programs and arguments are fixed. Never `py` (it can install Python).
var toolSpecs = []toolSpec{
	{"bash", []string{"--version"}, 5 * time.Second, "bash"},
	{"git", []string{"--version"}, 5 * time.Second, "git version"},
	{"gh", []string{"--version"}, 5 * time.Second, "gh version"},
	{"node", []string{"--version"}, 5 * time.Second, ""},
	{"npm", []string{"--version"}, 15 * time.Second, ""},
	{"python", []string{"--version"}, 5 * time.Second, "python"},
	{"python3", []string{"--version"}, 5 * time.Second, "python"},
	{"go", []string{"version"}, 10 * time.Second, "go version"},
	{"docker", []string{"--version"}, 10 * time.Second, "docker version"},
}

var versionRE = regexp.MustCompile(`\d+(?:\.\d+)+[A-Za-z0-9._+-]*`)

// versionParser takes the first version-like token on the first line that
// contains marker, so a program that prints something else is "broken" rather
// than reported with a made-up version.
func versionParser(marker string) func(string) (string, error) {
	return func(out string) (string, error) {
		for _, line := range strings.Split(out, "\n") {
			if marker != "" && !strings.Contains(strings.ToLower(line), marker) {
				continue
			}
			if v := versionRE.FindString(line); v != "" {
				return v, nil
			}
		}
		return "", fmt.Errorf("no version")
	}
}

// Reasons shown when a tool is not run (shared ones live in check).
const (
	reasonWSL   = "WSL launcher, not run (it starts a Linux VM)"
	reasonBatch = "batch file, not run (a timeout cannot stop what it starts)"
	reasonScan  = "PATH scan did not finish in time, nothing was run"
)

// toolGuard refuses what must not be run for a version probe.
func toolGuard(goos, tool string, installed func() bool) func(string) string {
	base := check.PathGuard(goos, installed)
	return func(path string) string {
		if base != nil {
			if r := base(path); r != "" {
				return r
			}
		}
		if classify(goos, tool, path) == ClassWSLLauncher {
			return reasonWSL
		}
		if goos == "windows" {
			l := strings.ToLower(path)
			if strings.HasSuffix(l, ".cmd") || strings.HasSuffix(l, ".bat") {
				return reasonBatch
			}
		}
		return ""
	}
}

// installs counts the distinct installations among the hits whose class passes.
func installs(t Tool, counts func(class string) bool) int {
	seen := map[string]bool{}
	for _, h := range t.Hits {
		if counts(h.Class) {
			seen[h.root] = true
		}
	}
	return len(seen)
}

func toolNames() []string {
	names := make([]string, len(toolSpecs))
	for i, s := range toolSpecs {
		names[i] = s.name
	}
	return names
}

func collectTools(ctx context.Context, sys System, opts check.Options) ([]Tool, PathInfo) {
	dirs, empty, relative, network := pathEntries(sys)
	info := PathInfo{Entries: len(dirs) + empty + relative + network, EmptyEntries: empty, RelativeEntries: relative, NetworkEntries: network}
	if sys.GOOS() == "windows" {
		info.GitBash = findGitBash(sys)
	}

	hits, complete := scanPathTimed(ctx, sys, dirs, toolNames())
	tools := make([]Tool, len(toolSpecs))
	if !complete {
		for i, s := range toolSpecs {
			tools[i] = Tool{Name: s.name, Status: string(check.StatusNotChecked), Detail: reasonScan, Hits: []Hit{}}
		}
		return tools, info
	}

	// A first hit the guard refuses is never handed to the runner: resolving
	// it (LookPath) could itself touch a Store alias, and the answer is known.
	refused := make([]string, len(toolSpecs))
	var checks []check.Check
	// tool -> position in checks; -1 refused by the guard, -2 not found by the walk.
	index := make([]int, len(toolSpecs))
	// Entries the walk did not search (network, beyond the cap): a "missing"
	// tool might be there, so say so.
	partial := info.NetworkEntries > 0 || len(dirs) > maxPathEntries
	for i, s := range toolSpecs {
		guard := toolGuard(sys.GOOS(), s.name, sys.DevToolsInstalled)
		h := hits[s.name]
		if len(h) == 0 {
			// Not on the searched PATH: do not let the runner look again (it would
			// also search entries the walk skipped on purpose, such as an offline share).
			index[i] = -2
			continue
		}
		program := h[0].path // run exactly the file the walk found first
		if refused[i] = guard(program); refused[i] != "" {
			index[i] = -1
			continue
		}
		index[i] = len(checks)
		checks = append(checks, check.Check{
			ID: s.name, Name: s.name, Group: "tools",
			Program: program, Args: s.args, Timeout: s.timeout,
			Parse: versionParser(s.marker), RejectPath: guard,
		})
	}
	results := check.Run(ctx, checks, opts)

	for i, s := range toolSpecs {
		t := Tool{Name: s.name, Hits: []Hit{}}
		switch {
		case index[i] == -2:
			t.Status = string(check.StatusMissing)
			if partial {
				t.Detail = "not found in the searched PATH entries; some entries are not searched"
			}
		case index[i] == -1:
			t.Status, t.Detail = string(check.StatusNotChecked), refused[i]
		default:
			r := results[index[i]]
			t.Status, t.Version = string(r.Status), r.Version
			if r.Status != check.StatusOK && r.Status != check.StatusMissing {
				t.Detail, t.fromTool = displayText(sys, r.Detail), r.Detail != ""
			}
			if r.Status == check.StatusMissing {
				// The walk saw a file but the system cannot resolve it.
				t.Status, t.Detail = string(check.StatusBroken), "found on PATH but the system could not resolve it"
			}
		}
		for n, h := range hits[s.name] {
			t.Hits = append(t.Hits, Hit{Order: n + 1, Class: h.class, Path: displayPath(sys, h.path), root: installRoot(sys.GOOS(), h.path), raw: h.path})
		}
		// A Store alias or the WSL launcher is not an installation of the tool.
		t.Duplicate = installs(t, func(c string) bool { return c != ClassStoreAlias && c != ClassWSLLauncher }) > 1
		tools[i] = t
	}
	return tools, info
}

// findGitBash looks for Git for Windows at its usual install locations, so a
// Git Bash that is not on PATH can be named in a hint.
func findGitBash(sys System) string {
	var bases []string
	for _, k := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if v := sys.Getenv(k); v != "" {
			bases = append(bases, joinPath("windows", v, `Git\bin\bash.exe`))
		}
	}
	if v := sys.Getenv("LOCALAPPDATA"); v != "" {
		bases = append(bases, joinPath("windows", v, `Programs\Git\bin\bash.exe`))
	}
	for _, p := range bases {
		if st := sys.Stat(p); st.Exists && !st.Dir {
			return displayPath(sys, p)
		}
	}
	return ""
}

// displayPath makes a path safe to print: the home directory becomes "~" and
// control characters and absurd lengths are removed.
func displayPath(sys System, p string) string {
	if home := sys.HomeDir(); home != "" && len(p) >= len(home) && strings.EqualFold(p[:len(home)], home) {
		if rest := p[len(home):]; rest == "" || rest[0] == '\\' || rest[0] == '/' {
			p = "~" + rest
		}
	}
	return stripControl(otherHome(p), 300)
}

// otherUserDir matches the start of another account's profile folder.
var otherUserDir = regexp.MustCompile(`(?i)^(?:[a-z]:\\users\\|/home/|/users/)([^\\/]+)`)

// notAUser are folders under Users or home that are not accounts.
var notAUser = map[string]bool{
	"public": true, "default": true, "default user": true, "all users": true,
	"shared": true, "linuxbrew": true,
}

// otherHome hides the account name in a path under someone else's profile
// folder (a PATH entry of another user, or of root's helper account).
func otherHome(p string) string {
	m := otherUserDir.FindStringSubmatch(p)
	if m == nil || notAUser[strings.ToLower(m[1])] {
		return p
	}
	return "~other" + p[len(m[0]):]
}

// displayText redacts the home directory inside free text (a tool's error).
func displayText(sys System, s string) string {
	if home := sys.HomeDir(); home != "" {
		for i := 0; i+len(home) <= len(s); i++ {
			if strings.EqualFold(s[i:i+len(home)], home) {
				s = s[:i] + "~" + s[i+len(home):]
			}
		}
	}
	return stripControl(s, 300)
}

func stripControl(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r < 32 || r == 127 || r == utf8.RuneError {
			continue
		}
		if n++; n > max {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
