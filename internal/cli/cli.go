// Package cli implements the hirad command line: argument handling and output.
package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/hirad121/hirad/internal/check"
	"github.com/hirad121/hirad/internal/doctor"
	"github.com/hirad121/hirad/internal/env"
	"github.com/hirad121/hirad/internal/version"
)

// Exit codes. Stable: scripts rely on them.
const (
	ExitOK       = 0 // success
	ExitFailed   = 1 // a required check was not OK (including not checked)
	ExitUsage    = 2 // bad command line
	ExitInternal = 3 // internal error
)

const helpText = `hirad - small developer tools

Usage:
  hirad <command> [options]

Commands:
  doctor    Check that your developer tools are installed and working
  env       Show machine and shell facts (OS, architecture) for you or an agent
  help      Show this help
  version   Show the version

Examples:
  hirad doctor
  hirad doctor core
  hirad doctor --json
  hirad env --json
  hirad version

Exit codes:
  0  success
  1  a required check failed
  2  usage error
  3  internal error
`

const doctorHelpText = `hirad doctor - check developer tools (read-only)

Usage:
  hirad doctor [group] [--json]

Options:
  --json    Print one JSON document on stdout instead of text (schema_version 1)

Checks run in parallel and never install, update or start anything.
Without a group, every implemented group runs.

Groups:
  %s

Examples:
  hirad doctor
  hirad doctor core
  hirad doctor --json

Exit codes:
  0  all required checks passed
  1  a required check did not pass (missing, broken, timed out or not checked)
  2  usage error
`

const envHelpText = `hirad env - show machine, shell and tool facts (read-only)

Usage:
  hirad env [--json] [--online]

Options:
  --json    Print one JSON document on stdout instead of text (schema_version 1, draft)
  --online  Also ask GitHub whether the gh login works (runs 'gh auth status')

Reports the OS and architecture (and emulation), the shell and terminal, console
encoding, administrator/root, WSL and containers, and the tools on PATH (every
copy, where it comes from, the version of the first one), the git identity (never the
email address), line endings, the folder (cloud-sync, git repo), and the gh token
variable names, with findings and fix hints.

It reads facts only. It never installs, updates or uploads anything, and it asks
a tool for its version only with a fixed argument, never a Microsoft Store alias,
the WSL launcher, a batch file or a macOS developer-tool shim without developer tools.

Exit codes:
  0  success
  1  interrupted (Ctrl+C): the report is incomplete
  2  usage error
`

// deps are the parts of the environment the commands depend on, replaceable in tests.
type deps struct {
	goos   string
	opts   check.Options
	sys    env.System                      // nil means the real machine
	checks func(goos string) []check.Check // nil means doctor.Checks
}

// Run executes the command line (args excludes the program name) and returns
// the process exit code. Results go to stdout, errors and diagnostics to
// stderr. Canceling ctx (Ctrl+C) stops running checks.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return run(ctx, args, stdout, stderr, deps{goos: runtime.GOOS})
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, d deps) int {
	if len(args) == 0 {
		return printHelp(stdout, stderr)
	}

	switch args[0] {
	case "help", "-h", "--help":
		if len(args) > 1 {
			return usageError(stderr, "help takes no arguments")
		}
		return printHelp(stdout, stderr)
	case "version", "--version":
		if len(args) > 1 {
			return usageError(stderr, "version takes no arguments")
		}
		return printVersion(stdout, stderr)
	case "doctor":
		return runDoctor(ctx, args[1:], stdout, stderr, d)
	case "env":
		return runEnv(ctx, args[1:], stdout, stderr, d)
	default:
		return usageError(stderr, fmt.Sprintf("unknown command %q", args[0]))
	}
}

func runEnv(ctx context.Context, args []string, stdout, stderr io.Writer, d deps) int {
	asJSON, online := false, false
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "--online":
			online = true
		case a == "-h" || a == "--help":
			if _, err := io.WriteString(stdout, envHelpText); err != nil {
				return writeFailed(stderr, err)
			}
			return ExitOK
		case strings.HasPrefix(a, "-"):
			return usageError(stderr, fmt.Sprintf("unknown option %q for env", a))
		default:
			return usageError(stderr, "env takes no arguments")
		}
	}

	var sys env.System = env.Host{}
	if d.sys != nil {
		sys = d.sys
	}
	report := env.Collect(ctx, sys, version.Version, d.opts, online)
	var err error
	if asJSON {
		err = env.RenderJSON(stdout, report)
	} else {
		err = env.RenderText(stdout, report)
	}
	if err != nil {
		return writeFailed(stderr, err)
	}
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "hirad: interrupted: the report is incomplete")
		return ExitFailed
	}
	return ExitOK
}

func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer, d deps) int {
	checksFor := d.checks
	if checksFor == nil {
		checksFor = doctor.Checks
	}
	all := checksFor(d.goos)

	group, asJSON := "", false
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case a == "-h" || a == "--help":
			if _, err := fmt.Fprintf(stdout, doctorHelpText, strings.Join(doctor.GroupNames(all), ", ")); err != nil {
				return writeFailed(stderr, err)
			}
			return ExitOK
		case strings.HasPrefix(a, "-"):
			return usageError(stderr, fmt.Sprintf("unknown option %q for doctor", a))
		case group == "":
			group = a
		default:
			return usageError(stderr, "doctor takes at most one group")
		}
	}

	checks, err := doctor.Filter(all, group)
	if err != nil {
		return usageError(stderr, err.Error())
	}

	results := check.Run(ctx, checks, d.opts)
	var renderErr error
	if asJSON {
		renderErr = doctor.RenderJSON(stdout, results, version.Version)
	} else {
		renderErr = doctor.Render(stdout, results)
	}
	if renderErr != nil {
		return writeFailed(stderr, renderErr)
	}
	if check.Summarize(results).Failed {
		return ExitFailed
	}
	return ExitOK
}

func printHelp(stdout, stderr io.Writer) int {
	if _, err := io.WriteString(stdout, helpText); err != nil {
		return writeFailed(stderr, err)
	}
	return ExitOK
}

func printVersion(stdout, stderr io.Writer) int {
	if _, err := fmt.Fprintln(stdout, version.String()); err != nil {
		return writeFailed(stderr, err)
	}
	return ExitOK
}

func usageError(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "hirad: %s\nRun 'hirad help' for usage.\n", msg)
	return ExitUsage
}

func writeFailed(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "hirad: cannot write output: %v\n", err)
	return ExitInternal
}
