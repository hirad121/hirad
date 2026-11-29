package check

// Summary counts results and decides whether the run failed.
type Summary struct {
	OK         int
	Missing    int // missing tools (optional ones are not warnings)
	Broken     int
	TimedOut   int
	NotChecked int
	Slow       int
	Warnings   int  // optional tools that are broken or timed out
	Failed     bool // a required check is not OK (including not checked)
}

// Summarize applies the exit rules: only a required check that is not OK fails
// the run; an optional missing tool is just "optional"; an optional broken or
// timed-out tool is a warning.
func Summarize(results []Result) Summary {
	var s Summary
	for _, r := range results {
		switch r.Status {
		case StatusOK:
			s.OK++
		case StatusMissing:
			s.Missing++
		case StatusBroken:
			s.Broken++
		case StatusTimedOut:
			s.TimedOut++
		case StatusNotChecked:
			s.NotChecked++
		}
		if r.Slow {
			s.Slow++
		}
		if r.Status == StatusOK {
			continue
		}
		if r.Required {
			s.Failed = true
		} else if r.Status == StatusBroken || r.Status == StatusTimedOut {
			s.Warnings++
		}
	}
	return s
}
