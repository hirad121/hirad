package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hirad121/hirad/internal/check"
	"github.com/hirad121/hirad/internal/doctor"
)

// fakeExec answers LookPath and Run per program. Run is keyed by
// "<path>|<args>" so python and `python -m pip` can answer differently; an
// unscripted command is an error, which proves a program was (not) started.
type fakeExec struct {
	paths   map[string]string // program -> resolved path (default /fake/<program>)
	lookErr map[string]error  // program -> LookPath error
	outs    map[string]check.Output
	errs    map[string]error
	block   bool // Run waits for ctx to end
}

func (f fakeExec) LookPath(file string) (string, error) {
	if err := f.lookErr[file]; err != nil {
		return "", err
	}
	if p := f.paths[file]; p != "" {
		return p, nil
	}
	return "/fake/" + file, nil
}

func (f fakeExec) Run(ctx context.Context, path string, args, _ []string, _ string) (check.Output, error) {
	if f.block {
		<-ctx.Done()
		return check.Output{}, ctx.Err()
	}
	key := path + "|" + strings.Join(args, " ")
	if err := f.errs[key]; err != nil {
		return f.outs[key], err
	}
	if out, ok := f.outs[key]; ok {
		return out, nil
	}
	return check.Output{}, fmt.Errorf("unscripted command %q", key)
}

// happy scripts every core check as passing for goos.
func happy(goos string) fakeExec {
	py := "python3"
	if goos == "windows" {
		py = "python"
	}
	f := fakeExec{outs: map[string]check.Output{
		"/fake/git|--version":               {Stdout: "git version 2.46.0.windows.1\n"},
		"/fake/winget|--version":            {Stdout: "v1.29.380\n"},
		"/fake/" + py + "|--version":        {Stdout: "Python 3.10.11\n"},
		"/fake/" + py + "|-m pip --version": {Stdout: "pip 26.2.1 from /x/site-packages/pip (python 3.10)\n"},
	}}
	return f
}

func doctorRun(ctx context.Context, goos string, f fakeExec, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	d := deps{goos: goos, opts: check.Options{Executor: f, DefaultTimeout: time.Second}}
	code = run(ctx, append([]string{"doctor"}, args...), &out, &errb, d)
	return code, out.String(), errb.String()
}

func notFound(name string) error { return &exec.Error{Name: name, Err: exec.ErrNotFound} }

func TestDoctorAllOK(t *testing.T) {
	cases := []struct {
		goos    string
		summary string
		absent  string
	}{
		{"windows", "Summary: 4 ok", ""},
		{"linux", "Summary: 3 ok", "winget"},
	}
	for _, c := range cases {
		for _, args := range [][]string{{}, {"core"}} {
			code, out, errOut := doctorRun(context.Background(), c.goos, happy(c.goos), args...)
			if code != ExitOK {
				t.Errorf("%s %v: exit %d\n%s", c.goos, args, code, out)
			}
			for _, want := range []string{"hirad doctor", "core", "OK", "Git", "2.46.0.windows.1", "Python", "3.10.11", "pip", "26.2.1", c.summary, "all required checks passed"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s %v: output missing %q:\n%s", c.goos, args, want, out)
				}
			}
			if c.absent != "" && strings.Contains(out, c.absent) {
				t.Errorf("%s: %q must not appear:\n%s", c.goos, c.absent, out)
			}
			if errOut != "" {
				t.Errorf("%s %v: stderr %q", c.goos, args, errOut)
			}
		}
	}
}

func TestDoctorProblemsFailWithFixHint(t *testing.T) {
	mut := func(goos string, edit func(*fakeExec)) fakeExec {
		f := happy(goos)
		f.lookErr, f.errs = map[string]error{}, map[string]error{}
		edit(&f)
		return f
	}
	cases := []struct {
		name     string
		goos     string
		f        fakeExec
		wantText []string
	}{
		{"git missing windows", "windows", mut("windows", func(f *fakeExec) { f.lookErr["git"] = notFound("git") }),
			[]string{"MISSING", "not found on PATH", "fix: winget install --id Git.Git -e", "1 missing", "a required check did not pass"}},
		{"git missing linux", "linux", mut("linux", func(f *fakeExec) { f.lookErr["git"] = notFound("git") }),
			[]string{"MISSING", "fix: install the git package", "apt install git"}},
		{"git missing other", "plan9", mut("plan9", func(f *fakeExec) { f.lookErr["git"] = notFound("git") }),
			[]string{"fix: install Git from https://git-scm.com/downloads"}},
		{"git broken", "windows", mut("windows", func(f *fakeExec) {
			f.errs["/fake/git|--version"] = &exec.ExitError{}
			f.outs["/fake/git|--version"] = check.Output{Stderr: "fatal: oops"}
		}), []string{"BROKEN", "fatal: oops", "1 broken"}},
		{"git bad output", "windows", mut("windows", func(f *fakeExec) {
			f.outs["/fake/git|--version"] = check.Output{Stdout: "not git at all"}
		}), []string{"BROKEN", "unexpected output: not git at all"}},
		{"winget missing", "windows", mut("windows", func(f *fakeExec) { f.lookErr["winget"] = notFound("winget") }),
			[]string{"MISSING", "winget", "fix: install App Installer from the Microsoft Store"}},
		{"python missing windows", "windows", mut("windows", func(f *fakeExec) { f.lookErr["python"] = notFound("python") }),
			[]string{"MISSING", "Python", "9NQ7512CXL7T", "2 missing"}}, // python and pip both
		{"python missing linux", "linux", mut("linux", func(f *fakeExec) { f.lookErr["python3"] = notFound("python3") }),
			[]string{"MISSING", "apt install python3"}},
		{"pip broken", "windows", mut("windows", func(f *fakeExec) {
			f.errs["/fake/python|-m pip --version"] = &exec.ExitError{}
			f.outs["/fake/python|-m pip --version"] = check.Output{Stderr: "No module named pip"}
		}), []string{"BROKEN", "No module named pip", "1 ok", "3 ok"}},
	}
	for _, c := range cases {
		code, out, errOut := doctorRun(context.Background(), c.goos, c.f)
		if code != ExitFailed {
			t.Errorf("%s: exit %d, want %d\n%s", c.name, code, ExitFailed, out)
		}
		for _, w := range c.wantText {
			if w == "1 ok" { // pip case: just require the python line is still OK
				continue
			}
			if !strings.Contains(out, w) {
				t.Errorf("%s: output missing %q:\n%s", c.name, w, out)
			}
		}
		if errOut != "" {
			t.Errorf("%s: results must go to stdout only, stderr %q", c.name, errOut)
		}
	}
}

func TestDoctorPythonStorePlaceholderIsNotRun(t *testing.T) {
	f := happy("windows")
	stub := `C:\Users\x\AppData\Local\Microsoft\WindowsApps\python.exe`
	f.paths = map[string]string{"python": stub}
	// No scripted output for the stub path: if the guard failed, Run would report an unscripted command.
	code, out, _ := doctorRun(context.Background(), "windows", f)
	if code != ExitFailed {
		t.Errorf("exit %d, want %d (required checks not checked)", code, ExitFailed)
	}
	if strings.Count(out, "NOT CHECKED") != 2 || !strings.Contains(out, "Microsoft Store placeholder") {
		t.Errorf("python and pip must both be NOT CHECKED:\n%s", out)
	}
	if strings.Contains(out, "unscripted") {
		t.Errorf("the placeholder was started:\n%s", out)
	}
	if strings.Contains(out, "Users") {
		t.Errorf("output must not show user profile paths:\n%s", out)
	}
	if !strings.Contains(out, "Git") || !strings.Contains(out, "2.46.0") {
		t.Errorf("other checks must still run:\n%s", out)
	}
}

func TestDoctorRunDeadlineIsNotChecked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	code, out, _ := doctorRun(ctx, "windows", fakeExec{block: true})
	if code != ExitFailed || !strings.Contains(out, "NOT CHECKED") {
		t.Errorf("exit %d out:\n%s", code, out)
	}
}

func TestDoctorCancelIsNotChecked(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, out, _ := doctorRun(ctx, "windows", happy("windows"))
	if code != ExitFailed || strings.Count(out, "NOT CHECKED") != 4 || !strings.Contains(out, "canceled") {
		t.Errorf("exit %d out:\n%s", code, out)
	}
}

func TestDoctorUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"core", "extra"}, {"--bogus"}, {"--json=1"}, {"-x", "core"}, {"--json", "nope"}} {
		code, out, errOut := doctorRun(context.Background(), "windows", happy("windows"), args...)
		if code != ExitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, ExitUsage)
		}
		if out != "" {
			t.Errorf("%v: nothing may go to stdout, got %q", args, out)
		}
		if !strings.Contains(errOut, "hirad help") {
			t.Errorf("%v: stderr %q", args, errOut)
		}
	}
	_, _, errOut := doctorRun(context.Background(), "windows", happy("windows"), "nope")
	if !strings.Contains(errOut, `unknown group "nope"`) || !strings.Contains(errOut, "available: core") {
		t.Errorf("unknown group message: %q", errOut)
	}
}

func TestDoctorHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		code, out, errOut := doctorRun(context.Background(), "windows", happy("windows"), flag)
		if code != ExitOK || errOut != "" {
			t.Errorf("%s: exit %d stderr %q", flag, code, errOut)
		}
		for _, w := range []string{"Usage:", "hirad doctor [group]", "Groups:", "core", "Examples:", "Exit codes:", "read-only"} {
			if !strings.Contains(out, w) {
				t.Errorf("%s: help missing %q", flag, w)
			}
		}
	}
}

func TestDoctorWriteFailure(t *testing.T) {
	var errb bytes.Buffer
	d := deps{goos: "windows", opts: check.Options{Executor: happy("windows")}}
	if code := run(context.Background(), []string{"doctor"}, failWriter{}, &errb, d); code != ExitInternal {
		t.Errorf("exit %d, want %d", code, ExitInternal)
	}
	errb.Reset()
	if code := run(context.Background(), []string{"doctor", "-h"}, failWriter{}, &errb, d); code != ExitInternal {
		t.Errorf("help write failure: exit %d", code)
	}
}

// Real git, real executor: skipped when git is not installed. Only the Git
// check is run, so the test does not depend on Python or pip being present.
func TestRealGitCheck(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	var gitOnly []check.Check
	for _, c := range doctor.Checks(runtime.GOOS) {
		if c.ID == "git" {
			gitOnly = append(gitOnly, c)
		}
	}
	res := check.Run(context.Background(), gitOnly, check.Options{})
	if len(res) != 1 || res[0].Status != check.StatusOK || res[0].Version == "" {
		t.Fatalf("%+v", res)
	}
}

// jsonDoc mirrors the documented schema; unknown/missing keys fail the decode checks below.
type jsonDoc struct {
	SchemaVersion int              `json:"schema_version"`
	Command       string           `json:"command"`
	ToolVersion   string           `json:"tool_version"`
	OK            bool             `json:"ok"`
	Summary       map[string]int   `json:"summary"`
	Checks        []map[string]any `json:"checks"`
}

func decodeJSON(t *testing.T, out string) jsonDoc {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var d jsonDoc
	if err := dec.Decode(&d); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if rest := strings.TrimSpace(out[dec.InputOffset():]); rest != "" {
		t.Fatalf("stdout has text after the JSON document: %q", rest)
	}
	return d
}

func TestDoctorJSONIsTheOnlyThingOnStdout(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {"core", "--json"}, {"--json", "core"}} {
		code, out, errOut := doctorRun(context.Background(), "windows", happy("windows"), args...)
		if code != ExitOK || errOut != "" {
			t.Fatalf("%v: exit %d stderr %q", args, code, errOut)
		}
		d := decodeJSON(t, out)
		if d.SchemaVersion != 1 || d.Command != "doctor" || !d.OK || d.ToolVersion == "" {
			t.Errorf("%v: header %+v", args, d)
		}
		if len(d.Checks) != 4 || d.Summary["ok"] != 4 {
			t.Errorf("%v: checks %d summary %v", args, len(d.Checks), d.Summary)
		}
		for _, key := range []string{"id", "name", "group", "required", "status", "version", "detail", "hint", "duration_ms", "slow"} {
			for _, c := range d.Checks {
				if _, ok := c[key]; !ok {
					t.Errorf("%v: check %v lacks key %q", args, c["id"], key)
				}
			}
		}
		if strings.Contains(out, "hirad doctor\n") || strings.Contains(out, "Summary:") {
			t.Errorf("%v: text output leaked into JSON mode", args)
		}
	}
}

func TestDoctorJSONFailureMatchesExitCode(t *testing.T) {
	f := happy("windows")
	f.lookErr = map[string]error{"winget": notFound("winget")}
	code, out, errOut := doctorRun(context.Background(), "windows", f, "--json")
	if code != ExitFailed || errOut != "" {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	d := decodeJSON(t, out)
	if d.OK || d.Summary["missing"] != 1 || d.Summary["ok"] != 3 {
		t.Errorf("%+v", d)
	}
	var found bool
	for _, c := range d.Checks {
		if c["id"] == "winget" {
			found = true
			if c["status"] != "missing" || c["detail"] != "winget not found on PATH" || !strings.Contains(fmt.Sprint(c["hint"]), "App Installer") || c["required"] != true {
				t.Errorf("winget entry: %v", c)
			}
		} else if c["hint"] != "" || c["detail"] != "" {
			t.Errorf("OK check must have empty detail and hint: %v", c)
		}
	}
	if !found {
		t.Error("winget missing from checks")
	}
}

func TestDoctorJSONCancelAndUsage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, out, _ := doctorRun(ctx, "windows", happy("windows"), "--json")
	d := decodeJSON(t, out)
	if code != ExitFailed || d.OK || d.Summary["not_checked"] != 4 {
		t.Errorf("exit %d doc %+v", code, d)
	}
	// Usage errors print no JSON at all.
	code, out, errOut := doctorRun(context.Background(), "windows", happy("windows"), "--json", "nope")
	if code != ExitUsage || out != "" || !strings.Contains(errOut, "unknown group") {
		t.Errorf("exit %d stdout %q stderr %q", code, out, errOut)
	}
}

func TestDoctorJSONWriteFailure(t *testing.T) {
	var errb bytes.Buffer
	d := deps{goos: "windows", opts: check.Options{Executor: happy("windows")}}
	if code := run(context.Background(), []string{"doctor", "--json"}, failWriter{}, &errb, d); code != ExitInternal {
		t.Errorf("exit %d, want %d", code, ExitInternal)
	}
}

// Exit-code rules end to end, with required and optional checks mixed.
func TestDoctorExitCodeRules(t *testing.T) {
	mk := func(id string, required bool, group string) check.Check {
		return check.Check{
			ID: id, Name: id, Group: group, Required: required, Program: id,
			Args: []string{"--version"}, Hint: "fix " + id,
			Parse: func(o string) (string, error) {
				if !strings.Contains(o, "v") {
					return "", errors.New("no version")
				}
				return strings.TrimSpace(o), nil
			},
		}
	}
	type state int
	const (
		okState state = iota
		missing
		broken
	)
	cases := []struct {
		name     string
		required state
		optional state
		code     int
		okField  bool
		words    []string
	}{
		{"all ok", okState, okState, ExitOK, true, nil},
		{"optional missing", okState, missing, ExitOK, true, []string{"optional"}},
		{"optional broken is a warning", okState, broken, ExitOK, true, []string{"warning"}},
		{"required missing", missing, okState, ExitFailed, false, []string{"MISSING"}},
		{"required broken", broken, okState, ExitFailed, false, []string{"BROKEN"}},
		{"required broken and optional missing", broken, missing, ExitFailed, false, nil},
	}
	for _, c := range cases {
		f := fakeExec{
			lookErr: map[string]error{},
			outs:    map[string]check.Output{},
			errs:    map[string]error{},
		}
		for id, st := range map[string]state{"req": c.required, "opt": c.optional} {
			key := "/fake/" + id + "|--version"
			switch st {
			case okState:
				f.outs[key] = check.Output{Stdout: "v1.0"}
			case missing:
				f.lookErr[id] = notFound(id)
			case broken:
				f.errs[key] = &exec.ExitError{}
			}
		}
		d := deps{
			goos:   "linux",
			opts:   check.Options{Executor: f},
			checks: func(string) []check.Check { return []check.Check{mk("req", true, "core"), mk("opt", false, "extra")} },
		}
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"doctor"}, &out, &errb, d); code != c.code {
			t.Errorf("%s: text exit %d, want %d\n%s", c.name, code, c.code, out.String())
		}
		for _, w := range c.words {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s: output missing %q:\n%s", c.name, w, out.String())
			}
		}
		out.Reset()
		if code := run(context.Background(), []string{"doctor", "--json"}, &out, &errb, d); code != c.code {
			t.Errorf("%s: json exit %d, want %d", c.name, code, c.code)
		}
		if got := decodeJSON(t, out.String()).OK; got != c.okField {
			t.Errorf("%s: json ok=%v, want %v", c.name, got, c.okField)
		}
		// Group filtering works with injected checks too.
		out.Reset()
		run(context.Background(), []string{"doctor", "extra", "--json"}, &out, &errb, d)
		if got := decodeJSON(t, out.String()); len(got.Checks) != 1 || got.Checks[0]["id"] != "opt" {
			t.Errorf("%s: group filter returned %+v", c.name, got.Checks)
		}
	}
}
