package check

import (
	"os"
	"regexp"
	"strings"
	"unicode"
)

const maxSnippetRunes = 200

// Snippet turns raw tool output into one short, safe line for display: the
// first non-empty line, the user's home directory replaced by "~", control
// characters removed, and length capped.
func Snippet(s string) string {
	line := ""
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			line = l
			break
		}
	}
	line = redactHome(line)
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, line)
	line = strings.Join(strings.Fields(line), " ")
	if r := []rune(line); len(r) > maxSnippetRunes {
		line = string(r[:maxSnippetRunes]) + "..." // ASCII on purpose: old Windows consoles garble the Unicode ellipsis
	}
	return line
}

func redactHome(s string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return s
	}
	// (?i): Windows paths are case-insensitive.
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(home))
	if err != nil {
		return s
	}
	return re.ReplaceAllLiteralString(s, "~")
}
