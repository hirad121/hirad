package env

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// RenderJSON writes the report as one JSON document and nothing else.
func RenderJSON(w io.Writer, r Report) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // keep > < & readable in messages
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

func yesNo(b *bool) string {
	switch {
	case b == nil:
		return "unknown"
	case *b:
		return "yes"
	}
	return "no"
}

// ascii replaces everything outside printable ASCII with "?": the Windows
// console may use a legacy code page. (JSON keeps real characters.)
func ascii(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c < 32 || c > 126 {
			c = '?'
		}
		b.WriteRune(c)
	}
	return b.String()
}

func statusWord(t Tool) string {
	switch t.Status {
	case "ok":
		return t.Version
	case "missing":
		return "missing"
	case "timed_out":
		return "timed out"
	case "not_checked":
		return "not run"
	}
	return t.Status
}

func renderTools(bw *bufio.Writer, r Report) {
	fmt.Fprintln(bw)
	pathLine := fmt.Sprintf("%d entries", r.Path.Entries)
	if skipped := r.Path.EmptyEntries + r.Path.RelativeEntries + r.Path.NetworkEntries; skipped > 0 {
		pathLine += fmt.Sprintf(" (not searched: %d empty, %d relative, %d network)", r.Path.EmptyEntries, r.Path.RelativeEntries, r.Path.NetworkEntries)
	}
	if r.Path.Entries == 0 {
		pathLine = "empty or not set"
	}
	fmt.Fprintf(bw, "  %-10s %s\n", "PATH", pathLine)
	fmt.Fprintln(bw)
	fmt.Fprintln(bw, "Tools (the first match on PATH runs)")
	for _, t := range r.Tools {
		line := fmt.Sprintf("  %-9s %-16s", t.Name, ascii(statusWord(t)))
		if len(t.Hits) > 0 {
			line += fmt.Sprintf(" %s [%s]", ascii(t.Hits[0].Path), t.Hits[0].Class)
		}
		fmt.Fprintln(bw, strings.TrimRight(line, " "))
		if t.Status != "ok" && t.Detail != "" {
			fmt.Fprintf(bw, "  %-9s %-16s %s\n", "", "", ascii(t.Detail))
		}
		for i, h := range t.Hits[min(1, len(t.Hits)):] {
			if i == 3 {
				fmt.Fprintf(bw, "  %-9s %-16s ... and %d more\n", "", "", len(t.Hits)-4)
				break
			}
			fmt.Fprintf(bw, "  %-9s %-16s also: %s [%s]\n", "", "", ascii(h.Path), h.Class)
		}
	}
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// RenderText writes a short human-readable report. ASCII only: the Windows
// console may use a legacy code page.
func RenderText(w io.Writer, r Report) error {
	bw := bufio.NewWriter(w)
	line := func(label, format string, a ...any) {
		fmt.Fprintf(bw, "  %-10s %s\n", label, fmt.Sprintf(format, a...))
	}

	fmt.Fprintln(bw, "hirad env")
	fmt.Fprintln(bw)
	osName := r.OS.Distro
	if osName == "" {
		osName = r.OS.Name
	}
	line("OS", "%s, version %s", osName, orUnknown(r.OS.Version))
	line("Arch", "%s build, %s machine", r.OS.ArchBinary, orUnknown(r.OS.ArchMachine))
	line("Shell", "%s (parent process: %s)", orUnknown(r.Shell.Kind), orUnknown(r.Shell.ParentProcess))
	if r.Shell.LoginShell != "" {
		line("Login", "%s", r.Shell.LoginShell)
	}
	if r.Shell.Terminal != "" {
		line("Terminal", "%s", r.Shell.Terminal)
	}
	line("Console", "%s", orUnknown(r.Console.Encoding))
	line("Elevated", "%s", yesNo(r.Privileges.Elevated))
	line("WSL", "%s", yesNo(r.OS.WSL))
	if r.OS.Container != nil {
		line("Container", "%s", yesNo(r.OS.Container))
	}
	renderTools(bw, r)
	fmt.Fprintln(bw)
	if len(r.Findings) == 0 {
		fmt.Fprintln(bw, "Findings: none")
	} else {
		fmt.Fprintln(bw, "Findings:")
		for _, f := range r.Findings {
			fmt.Fprintf(bw, "  %-7s %s\n", f.Severity, f.Message)
			if f.Hint != "" {
				fmt.Fprintf(bw, "  %-7s fix: %s\n", "", f.Hint)
			}
		}
	}
	return bw.Flush()
}
