// Package env collects read-only facts about the machine and shell that a
// developer or an AI agent needs before running commands. It never installs,
// updates, starts or uploads anything.
package env

// SchemaVersion is the version of the JSON output. It is not frozen until the
// first release that ships `hirad env`; after that, changing a field name,
// type or meaning requires a new version, and adding a field does not.
const SchemaVersion = 1

// Severity of a finding.
const (
	SeverityInfo   = "info"
	SeverityReview = "review"
	SeverityWarn   = "warn"
)

// Report is everything `hirad env` knows. Fields not yet probed are absent
// rather than guessed.
type Report struct {
	SchemaVersion int       `json:"schema_version"`
	Command       string    `json:"command"`
	ToolVersion   string    `json:"tool_version"`
	Redacted      bool      `json:"redacted"`
	OK            bool      `json:"ok"`
	OS            OS        `json:"os"`
	Findings      []Finding `json:"findings"`
}

// OS describes the operating system and architecture.
type OS struct {
	Name       string `json:"name"`        // windows, linux or darwin
	ArchBinary string `json:"arch_binary"` // architecture hirad itself was built for
}

// Finding is one thing worth knowing, with a stable rule id.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Hint     string `json:"hint"`
}

// System is the seam between probes and the real machine, so tests can fake
// every platform. More methods arrive with the platform probes.
type System interface {
	GOOS() string
	GOARCH() string
}

// Collect runs every probe and returns the report. It does not fail: a probe
// that cannot answer leaves its field empty.
func Collect(sys System, toolVersion string) Report {
	return Report{
		SchemaVersion: SchemaVersion,
		Command:       "env",
		ToolVersion:   toolVersion,
		OK:            true,
		OS:            OS{Name: sys.GOOS(), ArchBinary: sys.GOARCH()},
		Findings:      []Finding{},
	}
}
