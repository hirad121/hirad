package env

import "strings"

// clean keeps printable ASCII only and caps the length, so a hostile or odd
// value (a file name, an os-release line) cannot inject control characters or
// flood the report.
func clean(s string, max int) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < max; i++ {
		if c := s[i]; c >= 32 && c <= 126 {
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}

// cleanName is clean for file names: if something was there but nothing
// printable survived (a non-ASCII name), report "other" rather than nothing.
func cleanName(s string) string {
	c := clean(s, 64)
	if c == "" && strings.TrimSpace(s) != "" {
		return "other"
	}
	return c
}
