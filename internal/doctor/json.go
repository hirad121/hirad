package doctor

import (
	"encoding/json"
	"io"

	"github.com/hirad121/hirad/internal/check"
)

// SchemaVersion is the version of the JSON output. Changing a field name, type
// or meaning requires a new version; adding a field does not.
const SchemaVersion = 1

type jsonReport struct {
	SchemaVersion int         `json:"schema_version"`
	Command       string      `json:"command"`
	ToolVersion   string      `json:"tool_version"`
	OK            bool        `json:"ok"` // true when no required check failed (exit code 0)
	Summary       jsonSummary `json:"summary"`
	Checks        []jsonCheck `json:"checks"`
}

type jsonSummary struct {
	OK         int `json:"ok"`
	Missing    int `json:"missing"`
	Broken     int `json:"broken"`
	TimedOut   int `json:"timed_out"`
	NotChecked int `json:"not_checked"`
	Slow       int `json:"slow"`
	Warnings   int `json:"warnings"`
}

// jsonCheck has the same keys for every check. status is one of: ok, missing,
// broken, timed_out, not_checked. detail and hint are empty when status is ok.
type jsonCheck struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Group      string `json:"group"`
	Required   bool   `json:"required"`
	Status     string `json:"status"`
	Version    string `json:"version"`
	Detail     string `json:"detail"`
	Hint       string `json:"hint"`
	DurationMS int64  `json:"duration_ms"`
	Slow       bool   `json:"slow"`
}

// RenderJSON writes the results as one JSON document and nothing else.
func RenderJSON(w io.Writer, results []check.Result, toolVersion string) error {
	s := check.Summarize(results)
	rep := jsonReport{
		SchemaVersion: SchemaVersion,
		Command:       "doctor",
		ToolVersion:   toolVersion,
		OK:            !s.Failed,
		Summary: jsonSummary{
			OK: s.OK, Missing: s.Missing, Broken: s.Broken, TimedOut: s.TimedOut,
			NotChecked: s.NotChecked, Slow: s.Slow, Warnings: s.Warnings,
		},
		Checks: make([]jsonCheck, 0, len(results)),
	}
	for _, r := range results {
		c := jsonCheck{
			ID: r.ID, Name: r.Name, Group: r.Group, Required: r.Required,
			Status: string(r.Status), Version: r.Version,
			DurationMS: r.Duration.Milliseconds(), Slow: r.Slow,
		}
		if r.Status != check.StatusOK {
			c.Detail, c.Hint = r.Detail, r.Hint
		}
		rep.Checks = append(rep.Checks, c)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // keep > < & readable in messages
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
