package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hirad121/hirad/internal/env"
)

type fakeSys struct{ os, arch string }

func (f fakeSys) GOOS() string                  { return f.os }
func (f fakeSys) GOARCH() string                { return f.arch }
func (fakeSys) Getenv(string) string            { return "" }
func (fakeSys) ReadFile(string) ([]byte, error) { return nil, errors.New("no files") }
func (fakeSys) Exists(string) bool              { return false }
func (fakeSys) Native() env.Native              { return env.Native{} }
func (fakeSys) Stat(string) env.FileState       { return env.FileState{} }
func (fakeSys) SameFile(string, string) bool    { return false }
func (fakeSys) HomeDir() string                 { return "" }
func (fakeSys) DevToolsInstalled() bool         { return true }
func (fakeSys) Getwd() (string, error)          { return "", errors.New("no cwd") }

func runEnvCmd(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(context.Background(), append([]string{"env"}, args...), &o, &e, deps{sys: fakeSys{"linux", "arm64"}})
	return code, o.String(), e.String()
}

func TestEnvText(t *testing.T) {
	code, out, errOut := runEnvCmd(t)
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"hirad env", "linux", "arm64"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestEnvJSONOnlyJSONOnStdout(t *testing.T) {
	code, out, errOut := runEnvCmd(t, "--json")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	var v struct {
		Command string `json:"command"`
		OS      struct {
			Name string `json:"name"`
		} `json:"os"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if v.Command != "env" || v.OS.Name != "linux" {
		t.Errorf("got %+v", v)
	}
}

func TestEnvHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		code, out, _ := runEnvCmd(t, flag)
		if code != ExitOK || !strings.Contains(out, "hirad env") {
			t.Errorf("%s: code %d out %q", flag, code, out)
		}
	}
}

func TestEnvUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"extra"}, {"--json", "extra"}} {
		code, out, errOut := runEnvCmd(t, args...)
		if code != ExitUsage || out != "" || !strings.Contains(errOut, "hirad help") {
			t.Errorf("%v: code %d out %q err %q", args, code, out, errOut)
		}
	}
}

func TestHelpListsEnv(t *testing.T) {
	var o, e bytes.Buffer
	if code := run(context.Background(), []string{"help"}, &o, &e, deps{}); code != ExitOK || !strings.Contains(o.String(), "env ") {
		t.Errorf("help does not list env:\n%s", o.String())
	}
}

func TestEnvInterruptedIsNotSuccess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Ctrl+C before or during the run
	var o, e bytes.Buffer
	code := run(ctx, []string{"env"}, &o, &e, deps{sys: fakeSys{"linux", "arm64"}})
	if code != ExitFailed {
		t.Errorf("code %d, want %d", code, ExitFailed)
	}
	if !strings.Contains(e.String(), "interrupted") || !strings.Contains(o.String(), "hirad env") {
		t.Errorf("stderr %q stdout %q: the partial report is still printed", e.String(), o.String())
	}
}

func TestEnvOnlineFlag(t *testing.T) {
	code, out, errOut := runEnvCmd(t, "--online", "--json")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if !strings.Contains(out, `"online": true`) {
		t.Errorf("--online must be reported:\n%s", out)
	}
	_, out, _ = runEnvCmd(t, "--json")
	if !strings.Contains(out, `"online": false`) {
		t.Errorf("default is offline:\n%s", out)
	}
	if _, help, _ := runEnvCmd(t, "--help"); !strings.Contains(help, "--online") {
		t.Errorf("help must document --online:\n%s", help)
	}
}

// relPathSys has a relative PATH entry: one warn finding (relative_path_entry).
type relPathSys struct{ fakeSys }

func (relPathSys) Getenv(k string) string {
	if k == "PATH" {
		return ".:/usr/bin"
	}
	return ""
}

func runEnvWith(sys env.System, args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(context.Background(), append([]string{"env"}, args...), &o, &e, deps{sys: sys})
	return code, o.String(), e.String()
}

func TestEnvFailOn(t *testing.T) {
	sys := relPathSys{fakeSys{"linux", "amd64"}}
	cases := []struct {
		args []string
		code int
		ok   string // "ok" value expected in JSON
	}{
		{[]string{}, ExitOK, `"ok": true`}, // no flag: findings never change the exit code
		{[]string{"--fail-on", "warn"}, ExitFailed, `"ok": false`},
		{[]string{"--fail-on=warn"}, ExitFailed, `"ok": false`},
		{[]string{"--fail-on", "review"}, ExitFailed, `"ok": false`},
		{[]string{"--fail-on=info"}, ExitFailed, `"ok": false`},
	}
	for _, c := range cases {
		code, out, errOut := runEnvWith(sys, append([]string{"--json"}, c.args...)...)
		if code != c.code || !strings.Contains(out, c.ok) {
			t.Errorf("%v: code %d, want %d\n%s", c.args, code, c.code, out)
		}
		if c.code == ExitFailed && (!strings.Contains(errOut, "--fail-on") || !strings.Contains(errOut, "1 finding at or above")) {
			t.Errorf("%v: stderr %q", c.args, errOut)
		}
		if c.code == ExitOK && errOut != "" {
			t.Errorf("%v: stderr %q", c.args, errOut)
		}
		if c.code == ExitFailed && !strings.Contains(out, `"fail_on"`) {
			t.Errorf("%v: the report is still printed:\n%s", c.args, out)
		}
	}
	// A machine with no findings passes even the strictest level.
	if code, _, errOut := runEnvCmd(t, "--fail-on", "info"); code != ExitOK || errOut != "" {
		t.Errorf("clean machine: code %d stderr %q", code, errOut)
	}
}

func TestEnvFailOnUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"--fail-on"}, {"--fail-on="}, {"--fail-on", "fail"}, {"--fail-on=Warn"}, {"--fail-on", "--json"},
		{"--json", "--markdown"}, {"--markdown", "--json"},
	} {
		code, out, errOut := runEnvCmd(t, args...)
		if code != ExitUsage || out != "" || !strings.Contains(errOut, "hirad help") {
			t.Errorf("%v: code %d out %q err %q", args, code, out, errOut)
		}
	}
	if _, _, errOut := runEnvCmd(t, "--fail-on", "fail"); !strings.Contains(errOut, "info, review or warn") {
		t.Errorf("the error names the valid levels: %q", errOut)
	}
}

func TestEnvMarkdownIsRedactedAndFenced(t *testing.T) {
	code, out, errOut := runEnvCmd(t, "--markdown")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d stderr %q", code, errOut)
	}
	if !strings.HasPrefix(out, "### hirad env (hirad ") || strings.Count(out, "```") != 2 || !strings.Contains(out, "Redacted") {
		t.Errorf("markdown:\n%s", out)
	}
	// --redact on text and JSON.
	_, out, _ = runEnvCmd(t, "--json", "--redact")
	if !strings.Contains(out, `"redacted": true`) {
		t.Errorf("--redact must be reported:\n%s", out)
	}
	_, out, _ = runEnvCmd(t, "--json")
	if !strings.Contains(out, `"redacted": false`) {
		t.Errorf("default is not redacted:\n%s", out)
	}
	// --markdown with --redact is fine (redundant), and combines with --fail-on.
	if code, _, _ := runEnvWith(relPathSys{fakeSys{"linux", "amd64"}}, "--markdown", "--redact", "--fail-on", "warn"); code != ExitFailed {
		t.Errorf("markdown honors --fail-on: %d", code)
	}
}

func TestEnvHelpDocumentsNewFlags(t *testing.T) {
	_, help, _ := runEnvCmd(t, "--help")
	for _, want := range []string{"--markdown", "--redact", "--fail-on", "info, review or warn"} {
		if !strings.Contains(help, want) {
			t.Errorf("help must mention %q:\n%s", want, help)
		}
	}
}
