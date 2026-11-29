package env

import "strings"

func collectShell(sys System, n Native) Shell {
	s := Shell{
		Kind:          shellKind(n.ParentProcess),
		ParentProcess: cleanName(strings.TrimPrefix(n.ParentProcess, "-")),
		Terminal:      terminal(sys),
	}
	if sys.GOOS() != "windows" {
		if login := baseName(sys.Getenv("SHELL")); login != "" {
			s.LoginShell = shellKind(login)
		}
	}
	return s
}

// shellKind classifies a process file name. Anything that is not a known shell
// (an editor or agent that launched hirad directly) is "other"; no parent is "".
func shellKind(name string) string {
	// A login shell is started as "-zsh" (macOS ps shows it that way).
	n := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "-")
	n = strings.TrimSuffix(n, ".exe")
	switch n {
	case "":
		return ""
	case "powershell", "pwsh", "cmd", "bash", "zsh", "fish", "sh", "dash":
		return n
	case "nu", "nushell":
		return "nu"
	}
	return "other"
}

// terminal maps well-known terminal markers to fixed names; an unknown
// TERM_PROGRAM is reported as "other", never echoed.
func terminal(sys System) string {
	if tp := strings.ToLower(sys.Getenv("TERM_PROGRAM")); tp != "" {
		known := map[string]string{
			"vscode": "vscode", "apple_terminal": "apple-terminal", "iterm.app": "iterm2",
			"wezterm": "wezterm", "ghostty": "ghostty", "tmux": "tmux", "hyper": "hyper", "alacritty": "alacritty",
		}
		if v, ok := known[tp]; ok {
			return v
		}
		return "other"
	}
	if sys.Getenv("WT_SESSION") != "" {
		return "windows-terminal"
	}
	return ""
}
