// Package check runs read-only tool checks (is Git installed? which version?)
// with timeouts, bounded parallelism and sanitized output.
package check

import "time"

// Status is the outcome of one check.
type Status string

const (
	StatusOK         Status = "ok"
	StatusMissing    Status = "missing"     // not on PATH
	StatusBroken     Status = "broken"      // found, but failed or printed unexpected output
	StatusTimedOut   Status = "timed_out"   // did not answer in time
	StatusNotChecked Status = "not_checked" // skipped because checking it is not provably safe, or canceled
)

// Check describes one tool check as data. Program and Args are fixed by the
// program, never built from user input.
type Check struct {
	ID       string // stable machine id, e.g. "git"
	Name     string // display name
	Group    string // e.g. "core"
	Required bool   // a required check that is not OK fails the run
	Program  string // bare program name, looked up on PATH
	Args     []string
	Timeout  time.Duration // 0 means Options.DefaultTimeout
	// Parse extracts the version from the tool's combined output (stdout, then
	// stderr). A non-nil error marks the tool as broken.
	Parse func(output string) (version string, err error)
	// RejectPath, if set, is called with the resolved program path before the
	// program is run. A non-empty return value means "do not run it": the check
	// is reported as not checked with that reason (e.g. a Microsoft Store
	// placeholder that could open the Store).
	RejectPath func(path string) (reason string)
	Hint       string // fix hint, printed only, never run
}

// Result is the outcome of running one Check. It never contains file paths or
// raw environment data.
type Result struct {
	ID       string
	Name     string
	Group    string
	Required bool
	Status   Status
	Version  string
	Detail   string // short, sanitized explanation when Status is not OK
	Hint     string
	Duration time.Duration
	Slow     bool // finished OK but took longer than Options.SlowAfter
}
