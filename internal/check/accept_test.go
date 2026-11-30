package check

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// codeErr is a test double for a process that exited with a code.
type codeErr struct{ code int }

func (e codeErr) Error() string { return "exit status" }
func (e codeErr) ExitCode() int { return e.code }

func runOneCheck(t *testing.T, c Check, run func(context.Context, string, []string, []string, string) (Output, error)) Result {
	t.Helper()
	f := &fakeExec{run: run}
	return Run(context.Background(), []Check{c}, Options{Executor: f, Env: []string{"A=1"}, Dir: t.TempDir()})[0]
}

func TestAcceptExitPassesOutputToTheParser(t *testing.T) {
	var seen Output
	c := Check{
		ID: "g", Program: "g", AcceptExit: []int{1, 128},
		ParseOutput: func(o Output) (string, error) { seen = o; return "parsed", nil },
	}
	res := runOneCheck(t, c, func(context.Context, string, []string, []string, string) (Output, error) {
		return Output{Stdout: "out", Stderr: "fatal: x", ExitCode: 128}, codeErr{128}
	})
	if res.Status != StatusOK || res.Version != "parsed" {
		t.Fatalf("accepted exit must reach the parser: %+v", res)
	}
	if seen.Stdout != "out" || seen.Stderr != "fatal: x" || seen.ExitCode != 128 {
		t.Errorf("parser sees stdout, stderr and the code apart: %+v", seen)
	}
}

func TestOtherExitCodesAreStillBroken(t *testing.T) {
	c := Check{ID: "g", Program: "g", AcceptExit: []int{1}, ParseOutput: func(Output) (string, error) { return "x", nil }}
	res := runOneCheck(t, c, func(context.Context, string, []string, []string, string) (Output, error) {
		return Output{Stderr: "boom"}, codeErr{2}
	})
	if res.Status != StatusBroken {
		t.Errorf("code 2 is not accepted: %+v", res)
	}
	// Without AcceptExit nothing is accepted, and a non-exit error never is.
	c.AcceptExit = nil
	res = runOneCheck(t, c, func(context.Context, string, []string, []string, string) (Output, error) {
		return Output{}, codeErr{1}
	})
	if res.Status != StatusBroken {
		t.Errorf("no AcceptExit: %+v", res)
	}
	c.AcceptExit = []int{1}
	res = runOneCheck(t, c, func(context.Context, string, []string, []string, string) (Output, error) {
		return Output{}, exec.ErrNotFound
	})
	if res.Status != StatusBroken {
		t.Errorf("an error without an exit code is never accepted: %+v", res)
	}
}

func TestParseOutputWinsOverParseAndErrorsMeanBroken(t *testing.T) {
	c := Check{
		ID: "g", Program: "g",
		Parse:       func(string) (string, error) { return "old", nil },
		ParseOutput: func(Output) (string, error) { return "", exec.ErrNotFound },
	}
	res := runOneCheck(t, c, okOut("data"))
	if res.Status != StatusBroken || res.Version != "" {
		t.Errorf("a ParseOutput error is broken and ParseOutput wins: %+v", res)
	}
	c.ParseOutput = func(Output) (string, error) { return "new", nil }
	if res := runOneCheck(t, c, okOut("data")); res.Version != "new" {
		t.Errorf("ParseOutput must win: %+v", res)
	}
	c.ParseOutput, c.Parse = nil, nil
	if res := runOneCheck(t, c, okOut("data")); res.Status != StatusBroken || !strings.Contains(res.Detail, "no parser") {
		t.Errorf("no parser at all: %+v", res)
	}
}

func TestCheckEnvIsAddedAfterSafeEnv(t *testing.T) {
	var got []string
	c := Check{ID: "g", Program: "g", Env: []string{"GIT_TERMINAL_PROMPT=0", "GOTOOLCHAIN=auto"}, Parse: func(string) (string, error) { return "v", nil }}
	runOneCheck(t, c, func(_ context.Context, _ string, _ []string, env []string, _ string) (Output, error) {
		got = env
		return Output{}, nil
	})
	joined := "\n" + strings.Join(got, "\n") + "\n"
	if !strings.Contains(joined, "\nGIT_TERMINAL_PROMPT=0\n") || !strings.Contains(joined, "\nA=1\n") {
		t.Errorf("env: %v", got)
	}
	// Check.Env comes last, so it wins over SafeEnv and the parent.
	if i, j := strings.LastIndex(joined, "GOTOOLCHAIN=local"), strings.LastIndex(joined, "GOTOOLCHAIN=auto"); i < 0 || j < i {
		t.Errorf("Check.Env must come after SafeEnv: %v", got)
	}
}

func TestOSExecutorReportsTheExitCode(t *testing.T) {
	path, args, env := helper(t, "fail") // exits 7
	out, err := OSExecutor{}.Run(context.Background(), path, args, env, t.TempDir())
	if err == nil || out.ExitCode != 7 {
		t.Errorf("err %v exit code %d, want 7", err, out.ExitCode)
	}
	path, args, env = helper(t, "ok")
	out, err = OSExecutor{}.Run(context.Background(), path, args, env, t.TempDir())
	if err != nil || out.ExitCode != 0 {
		t.Errorf("success: err %v code %d", err, out.ExitCode)
	}
}
