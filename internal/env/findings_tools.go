package env

import (
	"fmt"

	"github.com/hirad121/hirad/internal/check"
)

// toolFindings turns the PATH facts into advice: a WSL bash, duplicate
// installs, Store aliases, missing macOS developer tools, relative PATH entries.
// userInstalled counts the installations a person made: not the operating
// system's own, not a Store alias, not the WSL launcher.
func userInstalled(t Tool) int {
	return installs(t, func(class string) bool {
		switch class {
		case ClassSystem, ClassSystemShim, ClassStoreAlias, ClassWSLLauncher:
			return false
		}
		return true
	})
}

func toolFindings(r Report) []Finding {
	var out []Finding
	add := func(rule, sev, msg, hint string) {
		out = append(out, Finding{Rule: rule, Severity: sev, Message: msg, Hint: hint})
	}
	first := func(t Tool) string {
		if len(t.Hits) == 0 {
			return ""
		}
		return t.Hits[0].Class
	}

	wslBash := false
	for _, t := range r.Tools {
		if t.Name == "bash" && first(t) == ClassWSLLauncher {
			wslBash = true
			hint := "Install Git for Windows, or call the bash you mean by its full path."
			if r.Path.GitBash != "" {
				hint = "Run scripts with Git Bash: " + callGitBash(r)
			}
			add("bash_is_wsl", SeverityReview, "bash on PATH is the WSL launcher: scripts run inside Linux, not in Git Bash", hint)
		}
	}
	// bash_is_wsl already names Git Bash; do not say it twice.
	if r.Path.GitBash != "" && !wslBash {
		onPath := false
		for _, t := range r.Tools {
			for _, h := range t.Hits {
				if t.Name == "bash" && h.Class == ClassGitBash {
					onPath = true
				}
			}
		}
		if !onPath {
			add("git_bash_not_on_path", SeverityInfo, "Git Bash is installed but not on PATH",
				"Call it by its full path: "+callGitBash(r))
		}
	}
	for _, t := range r.Tools {
		// A system copy shadowed by an installed one (python in /usr/local and
		// /usr/bin) is normal; two installed copies are worth a look.
		if n := userInstalled(t); n >= 2 {
			find := "type -a " + t.Name
			if r.OS.Name == "windows" {
				find = "where.exe " + t.Name
			}
			add("duplicate_tool", SeverityReview,
				fmt.Sprintf("%s is installed %d times on PATH; the first one wins", t.Name, n),
				fmt.Sprintf("Run '%s' to see them; uninstall or reorder the one you do not want.", find))
		}
	}
	for _, t := range r.Tools {
		if first(t) == ClassStoreAlias {
			add("store_alias_first", SeverityReview,
				fmt.Sprintf("%s on PATH is a Microsoft Store app alias; it can open the Store instead of running", t.Name),
				"Install the real tool, or turn off its App execution alias in Settings > Apps > Advanced app settings.")
		}
	}
	if r.OS.Name == "darwin" {
		for _, t := range r.Tools {
			if first(t) == ClassSystemShim && t.Detail == check.ReasonAppleShim {
				add("macos_clt_missing", SeverityReview,
					fmt.Sprintf("%s is a macOS developer-tools shim and developer tools could not be confirmed, so it was not run", t.Name),
					"Check 'xcode-select -p'; if it prints an error, run 'xcode-select --install' (hirad never installs anything).")
				break
			}
		}
	}
	if n := r.Path.RelativeEntries; n > 0 {
		add("relative_path_entry", SeverityWarn,
			fmt.Sprintf("PATH has %d relative %s; a program in the current folder could run", n, plural(n, "entry", "entries")),
			"Remove relative entries (such as '.') from PATH.")
	}
	if n := r.Path.EmptyEntries; n > 0 {
		// An empty entry means the current folder on Unix. On Windows it is
		// usually a stray semicolon, and how it is treated was not verified.
		sev, msg := SeverityWarn, fmt.Sprintf("PATH has %d empty %s; on Unix an empty entry means the current folder", n, plural(n, "entry", "entries"))
		if r.OS.Name == "windows" {
			sev, msg = SeverityReview, fmt.Sprintf("PATH has %d empty %s (often a stray semicolon); some tools treat an empty entry as the current folder", n, plural(n, "entry", "entries"))
		}
		add("empty_path_entry", sev, msg, "Remove the extra separator (a trailing or doubled one) from PATH.")
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// callGitBash shows how to run a script with the Git Bash found off PATH, in
// the syntax of the shell that started hirad (PowerShell by default).
func callGitBash(r Report) string {
	if r.Redacted {
		return `bin\bash.exe in your Git for Windows folder (path hidden by --redact)`
	}
	if r.Shell.Kind == "cmd" {
		return fmt.Sprintf("\"%s\" script.sh", r.Path.GitBash)
	}
	return fmt.Sprintf("& '%s' script.sh", r.Path.GitBash)
}
