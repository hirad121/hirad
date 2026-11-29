// Package doctor defines the read-only tool checks behind `hirad doctor` and
// renders their results as text.
package doctor

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

// GroupCore is the group of tools Hirad needs. Required checks live here.
const GroupCore = "core"

// Checks returns every implemented check, in display order. goos selects
// platform-specific checks and fix hints (print-only; the user runs them).
func Checks(goos string) []check.Check {
	checks := []check.Check{gitCheck(goos)}
	if goos == "windows" { // winget exists only on Windows
		checks = append(checks, wingetCheck())
	}
	return append(checks, pythonCheck(goos), pipCheck(goos))
}

// GroupNames returns the distinct group names of checks, in order.
func GroupNames(checks []check.Check) []string {
	var names []string
	seen := map[string]bool{}
	for _, c := range checks {
		if !seen[c.Group] {
			seen[c.Group] = true
			names = append(names, c.Group)
		}
	}
	return names
}

// Filter returns the checks of one group, or all checks when group is empty.
func Filter(checks []check.Check, group string) ([]check.Check, error) {
	if group == "" {
		return checks, nil
	}
	var out []check.Check
	for _, c := range checks {
		if c.Group == group {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("unknown group %q (available: %s)", group, strings.Join(GroupNames(checks), ", "))
	}
	return out, nil
}

func gitCheck(goos string) check.Check {
	hint := "install Git from https://git-scm.com/downloads"
	switch goos {
	case "windows":
		hint = "winget install --id Git.Git -e"
	case "linux":
		hint = "install the git package with your package manager, e.g. sudo apt install git"
	}
	return check.Check{
		ID: "git", Name: "Git", Group: GroupCore, Required: true,
		Program: "git", Args: []string{"--version"},
		Timeout: 5 * time.Second, Parse: parseGit, Hint: hint,
	}
}

func wingetCheck() check.Check {
	return check.Check{
		ID: "winget", Name: "winget", Group: GroupCore, Required: true,
		Program: "winget", Args: []string{"--version"},
		Timeout: 10 * time.Second, Parse: parseWinget,
		Hint: "install App Installer from the Microsoft Store (https://apps.microsoft.com/detail/9nblggh4nns1)",
	}
}

// pythonHint is print-only. On Windows the Python Install Manager is the
// documented route (evidence: notes/VERIFIED_FACTS.md).
func pythonHint(goos string) string {
	switch goos {
	case "windows":
		return "winget install --id 9NQ7512CXL7T --exact --source msstore, then run py install (see py help install); or install Python from https://www.python.org/downloads/"
	case "linux":
		return "install Python 3 with your package manager, e.g. sudo apt install python3 python3-pip"
	}
	return "install Python from https://www.python.org/downloads/"
}

// pythonProgram is the executable name to look up. We never run the "py"
// launcher: with no runtime installed it may install one.
func pythonProgram(goos string) string {
	if goos == "windows" {
		return "python"
	}
	return "python3"
}

func pythonCheck(goos string) check.Check {
	return check.Check{
		ID: "python", Name: "Python", Group: GroupCore, Required: true,
		Program: pythonProgram(goos), Args: []string{"--version"},
		Timeout: 5 * time.Second, Parse: parsePython, Hint: pythonHint(goos),
		RejectPath: storePlaceholderGuard(goos),
	}
}

// pipCheck runs pip through the same python as pythonCheck (first on PATH).
func pipCheck(goos string) check.Check {
	return check.Check{
		ID: "pip", Name: "pip", Group: GroupCore, Required: true,
		Program: pythonProgram(goos), Args: []string{"-m", "pip", "--version"},
		Timeout: 10 * time.Second, Parse: parsePip, Hint: pythonHint(goos),
		RejectPath: storePlaceholderGuard(goos),
	}
}

// storePlaceholderGuard refuses to run anything resolved under a WindowsApps
// folder: a Microsoft Store placeholder can open the Store. Real Store-installed
// Python is also refused (conservative; it cannot be told apart without
// running it).
func storePlaceholderGuard(goos string) func(string) string {
	if goos != "windows" {
		return nil
	}
	return func(path string) string {
		if strings.Contains(strings.ToLower(strings.ReplaceAll(path, "/", `\`)), `\windowsapps\`) {
			return "Microsoft Store placeholder (WindowsApps), not run; install Python or turn off the python.exe App execution alias"
		}
		return ""
	}
}

var (
	gitVersionRE    = regexp.MustCompile(`git version (\S+)`)
	wingetVersionRE = regexp.MustCompile(`v?(\d+\.\d+\.\d+(?:\.\d+)?)`)
	pythonVersionRE = regexp.MustCompile(`Python (\d+\.\d+(?:\.\d+)?\S*)`)
	pipVersionRE    = regexp.MustCompile(`pip (\d+(?:\.\d+)+\S*)`)
)

func parseGit(output string) (string, error) { return firstMatch(gitVersionRE, output, "git version") }
func parseWinget(output string) (string, error) {
	return firstMatch(wingetVersionRE, output, "winget version")
}
func parsePython(output string) (string, error) {
	return firstMatch(pythonVersionRE, output, "Python version")
}
func parsePip(output string) (string, error) { return firstMatch(pipVersionRE, output, "pip version") }

func firstMatch(re *regexp.Regexp, output, what string) (string, error) {
	m := re.FindStringSubmatch(output)
	if m == nil {
		return "", fmt.Errorf("no %s in output", what)
	}
	return m[1], nil
}
