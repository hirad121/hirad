package env

// Placeholders keep "is set" and "was there text" visible while the value is gone.
const (
	hidden       = "(hidden)"
	hiddenDetail = "(hidden by --redact)"
)

// redact removes what is personal or specific to this machine, in place:
// paths shrink to the file name (the class stays), the git name and gh login
// become a placeholder, only the github.com host is kept, and text that a
// tool printed is dropped. It runs before the findings are built, so no
// finding can carry a value that was hidden. Fixed words, counts, classes,
// versions and variable names are not personal and stay.
func redact(r *Report) {
	r.Redacted = true
	for i := range r.Tools {
		t := &r.Tools[i]
		for j := range t.Hits {
			t.Hits[j].Path = baseName(t.Hits[j].Path)
		}
		if t.fromTool {
			t.Detail = hiddenDetail
		}
	}
	if r.Path.GitBash != "" {
		r.Path.GitBash = hidden
	}
	if r.Git.fromTool {
		r.Git.Detail = hiddenDetail
	}
	if r.Git.Identity.Name != "" {
		r.Git.Identity.Name = hidden
	}
	a := &r.GH.Auth
	if a.Login != "" {
		a.Login = hidden
	}
	if a.Host != "" && a.Host != "github.com" {
		a.Host = hidden
	}
}

// ValidSeverity reports whether s is a severity that --fail-on accepts.
func ValidSeverity(s string) bool { return severityRank(s) > 0 }

func severityRank(s string) int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityReview:
		return 2
	case SeverityWarn:
		return 3
	}
	return 0
}

// CountAtLeast counts the findings at or above the severity; an empty or unknown level counts none.
func (r Report) CountAtLeast(level string) int {
	min := severityRank(level)
	if min == 0 {
		return 0
	}
	n := 0
	for _, f := range r.Findings {
		if severityRank(f.Severity) >= min {
			n++
		}
	}
	return n
}
