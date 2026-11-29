package doctor

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/hirad121/hirad/internal/check"
)

// Render writes results as grouped text to w. Order follows results. Output
// uses words, never color or symbols alone.
func Render(w io.Writer, results []check.Result) error {
	bw := bufio.NewWriter(w)

	nameWidth := 0
	for _, r := range results {
		if len(r.Name) > nameWidth {
			nameWidth = len(r.Name)
		}
	}

	fmt.Fprintln(bw, "hirad doctor")
	group := ""
	for i, r := range results {
		if i == 0 || r.Group != group {
			group = r.Group
			fmt.Fprintf(bw, "\n%s\n", group)
		}
		fmt.Fprintf(bw, "  %-11s %-*s  %s\n", label(r), nameWidth, r.Name, text(r))
		if r.Status != check.StatusOK && r.Hint != "" {
			fmt.Fprintf(bw, "  %-11s %-*s  fix: %s\n", "", nameWidth, "", r.Hint)
		}
	}

	s := check.Summarize(results)
	fmt.Fprintf(bw, "\nSummary: %s\n", summaryCounts(s))
	if s.Failed {
		fmt.Fprintln(bw, "Result: a required check did not pass")
	} else {
		fmt.Fprintln(bw, "Result: all required checks passed")
	}
	return bw.Flush()
}

func label(r check.Result) string {
	switch r.Status {
	case check.StatusOK:
		return "OK"
	case check.StatusMissing:
		if r.Required {
			return "MISSING"
		}
		return "optional"
	case check.StatusBroken:
		if r.Required {
			return "BROKEN"
		}
		return "warning"
	case check.StatusTimedOut:
		if r.Required {
			return "TIMED OUT"
		}
		return "warning"
	default:
		if r.Required {
			return "NOT CHECKED"
		}
		return "skipped"
	}
}

func text(r check.Result) string {
	if r.Status != check.StatusOK {
		return r.Detail
	}
	if r.Slow {
		return fmt.Sprintf("%s (slow: %.1fs)", r.Version, r.Duration.Seconds())
	}
	return r.Version
}

func summaryCounts(s check.Summary) string {
	var parts []string
	add := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(s.OK, "ok")
	add(s.Missing, "missing")
	add(s.Broken, "broken")
	add(s.TimedOut, "timed out")
	add(s.NotChecked, "not checked")
	add(s.Slow, "slow")
	if len(parts) == 0 {
		return "nothing checked"
	}
	return strings.Join(parts, ", ")
}
