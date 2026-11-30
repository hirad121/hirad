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
}

// Hit is one copy of a tool on PATH, in PATH order.
type Hit struct {
	Order int    `json:"order"` // 1 is the one that runs
	Class string `json:"class"`
	Path  string `json:"path"` // home replaced by ~, control characters removed
	root  string // installation, so entry points of one install count once
}

// PathInfo describes PATH itself.
type PathInfo struct {
	Entries         int    `json:"entries"`          // directories in PATH, including skipped ones
	RelativeEntries int    `json:"relative_entries"` // empty or relative entries, never searched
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
	dirs, relative, network := pathEntries(sys)
	info := PathInfo{Entries: len(dirs) + relative + network, RelativeEntries: relative, NetworkEntries: network}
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

	checks := make([]check.Check, len(toolSpecs))
	for i, s := range toolSpecs {
		program := s.name
		if h := hits[s.name]; len(h) > 0 {
			program = h[0].path // run exactly the file the walk found first
		}
		checks[i] = check.Check{
			ID: s.name, Name: s.name, Group: "tools",
			Program: program, Args: s.args, Timeout: s.timeout,
			Parse:      versionParser(s.marker),
			RejectPath: toolGuard(sys.GOOS(), s.name, sys.DevToolsInstalled),
		}
	}
	results := check.Run(ctx, checks, opts)

	for i, s := range toolSpecs {
		r := results[i]
		t := Tool{Name: s.name, Status: string(r.Status), Version: r.Version, Hits: []Hit{}}
		if r.Status != check.StatusOK && r.Status != check.StatusMissing {
			t.Detail = displayText(sys, r.Detail)
		}
		for n, h := range hits[s.name] {
			t.Hits = append(t.Hits, Hit{Order: n + 1, Class: h.class, Path: displayPath(sys, h.path), root: installRoot(sys.GOOS(), h.path)})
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
	return stripControl(p, 300)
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
