package env

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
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
