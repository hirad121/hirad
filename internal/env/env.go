// Package env collects read-only facts about the machine and shell that a
// developer or an AI agent needs before running commands. It never installs,
// updates, starts or uploads anything.
package env

import (
	"context"

	"github.com/hirad121/hirad/internal/check"
)

// SchemaVersion is the version of the JSON output. It is not frozen until the
// first release that ships `hirad env`; after that, changing a field name,
// type or meaning requires a new version, and adding a field does not.
const SchemaVersion = 1

// Severity of a finding.
const (
	SeverityInfo   = "info"
	SeverityReview = "review"
	SeverityWarn   = "warn"
)

// Report is everything `hirad env` knows. An empty string means "unknown" and a
// null yes/no value means "unknown or not applicable"; nothing is guessed.
type Report struct {
	SchemaVersion int        `json:"schema_version"`
	Command       string     `json:"command"`
	ToolVersion   string     `json:"tool_version"`
	Redacted      bool       `json:"redacted"` // paths, names and tool output text are hidden
	Online        bool       `json:"online"`   // network probes (gh auth status) were allowed
	FailOn        string     `json:"fail_on"`  // severity that makes ok false; "" when not asked
	OK            bool       `json:"ok"`       // no finding at or above fail_on (always true without it)
	OS            OS         `json:"os"`
	Shell         Shell      `json:"shell"`
	Console       Console    `json:"console"`
	Privileges    Privileges `json:"privileges"`
	Path          PathInfo   `json:"path"`
	Tools         []Tool     `json:"tools"`
	Cwd           Cwd        `json:"cwd"`
	Git           Git        `json:"git"`
	GH            GH         `json:"gh"`
	Findings      []Finding  `json:"findings"`
}

// OS describes the operating system and architecture.
type OS struct {
	Name        string `json:"name"`         // windows, linux or darwin
	Version     string `json:"version"`      // kernel or OS version, e.g. 10.0.26200
	Distro      string `json:"distro"`       // Windows 11, macOS, Ubuntu 24.04.5 LTS
	ArchBinary  string `json:"arch_binary"`  // architecture hirad itself was built for
	ArchMachine string `json:"arch_machine"` // architecture of the machine, when it can be told
	Translated  *bool  `json:"translated"`   // hirad runs emulated (Rosetta, Windows on ARM)
	WSL         *bool  `json:"wsl"`          // running inside Windows Subsystem for Linux
	Container   *bool  `json:"container"`    // running inside a container (Linux only)
}

// Shell describes who started hirad. Only file names are reported, never paths.
type Shell struct {
	Kind          string `json:"kind"`           // powershell, pwsh, cmd, bash, zsh, fish, sh, dash, nu, other or ""
	ParentProcess string `json:"parent_process"` // file name of the parent process
	LoginShell    string `json:"login_shell"`    // from $SHELL (Unix), same vocabulary as kind
	Terminal      string `json:"terminal"`       // windows-terminal, vscode, iterm2, ... or other
}

// Console describes the text encoding of the terminal.
type Console struct {
	Encoding string `json:"encoding"` // utf-8, cp437, ... or ""
	UTF8     *bool  `json:"utf8"`
}

// Privileges describes the rights hirad runs with.
type Privileges struct {
	Elevated *bool `json:"elevated"` // administrator (Windows) or root (Unix)
}

// Finding is one thing worth knowing, with a stable rule id.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Hint     string `json:"hint"`
}

// Settings are the choices of one run.
type Settings struct {
	Online bool   // allow probes that ask the network (gh auth status)
	Redact bool   // hide paths, names and text that came from a tool's output
	FailOn string // "" or a severity (see ValidSeverity): ok is false when a finding reaches it
}

// Collect runs every probe and returns the report. It does not fail: a probe
// that cannot answer leaves its field empty. opts configures the runner that
// asks tools for their version (zero value: real processes, safe defaults).
func Collect(ctx context.Context, sys System, toolVersion string, opts check.Options, cfg Settings) Report {
	native := sys.Native()
	r := Report{
		SchemaVersion: SchemaVersion,
		Command:       "env",
		ToolVersion:   toolVersion,
		OK:            true,
		Online:        cfg.Online,
		FailOn:        cfg.FailOn,
		OS:            collectOS(sys, native),
		Shell:         collectShell(sys, native),
		Console:       collectConsole(sys, native),
		Privileges:    Privileges{Elevated: native.Elevated},
	}
	r.Tools, r.Path = collectTools(ctx, sys, opts)
	r.Cwd, r.Git, r.GH = collectRepoFacts(ctx, sys, opts, cfg.Online, r.Tools)
	if cfg.Redact {
		redact(&r) // before the findings, so no finding can carry a hidden value
	}
	r.Findings = findings(r)
	r.OK = r.CountAtLeast(cfg.FailOn) == 0
	return r
}
