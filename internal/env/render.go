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
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// RenderText writes a short human-readable report. ASCII only: the Windows
// console may use a legacy code page.
func RenderText(w io.Writer, r Report) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "hirad env")
	fmt.Fprintln(bw)
	fmt.Fprintf(bw, "  %-10s %s\n", "OS", r.OS.Name)
	fmt.Fprintf(bw, "  %-10s %s (hirad build)\n", "Arch", r.OS.ArchBinary)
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
