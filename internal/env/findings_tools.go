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

	for _, t := range r.Tools {
		if t.Name == "bash" && first(t) == ClassWSLLauncher {
			hint := "Install Git for Windows, or call the bash you mean by its full path."
			if r.Path.GitBash != "" {
				hint = fmt.Sprintf("Run scripts with Git Bash: & '%s' script.sh", r.Path.GitBash)
			}
			add("bash_is_wsl", SeverityReview, "bash on PATH is the WSL launcher: scripts run inside Linux, not in Git Bash", hint)
		}
	}
	if r.Path.GitBash != "" {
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
				fmt.Sprintf("Call it by its full path: & '%s' script.sh", r.Path.GitBash))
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
	if r.Path.RelativeEntries > 0 {
		add("relative_path_entry", SeverityWarn,
			fmt.Sprintf("PATH has %d empty or relative entries; a program in the current folder could run", r.Path.RelativeEntries),
			"Remove empty and relative entries (such as '.') from PATH.")
	}
	return out
}
