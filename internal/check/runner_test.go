package check

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeExec scripts LookPath and Run by program name.
type fakeExec struct {
	look   func(file string) (string, error)
	run    func(ctx context.Context, path string, args, env []string, dir string) (Output, error)
	active atomic.Int32
	max    atomic.Int32
	envs   sync.Map // path -> env seen
}

func (f *fakeExec) LookPath(file string) (string, error) {
	if f.look != nil {
		return f.look(file)
	}
	return "/fake/" + file, nil
}

func (f *fakeExec) Run(ctx context.Context, path string, args, env []string, dir string) (Output, error) {
	n := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.max.Load()
		if n <= m || f.max.CompareAndSwap(m, n) {
			break
		}
	}
	f.envs.Store(path, env)
	return f.run(ctx, path, args, env, dir)
}

func okOut(s string) func(context.Context, string, []string, []string, string) (Output, error) {
	return func(context.Context, string, []string, []string, string) (Output, error) {
		return Output{Stdout: s}, nil
	}
}

func parseWord(out string) (string, error) {
	f := strings.Fields(out)
	if len(f) == 0 || !strings.HasPrefix(f[len(f)-1], "v") {
		return "", errors.New("no version")
	}
	return f[len(f)-1], nil
}

func chk(id string, required bool) Check {
	return Check{ID: id, Name: id, Group: "core", Required: required, Program: id, Parse: parseWord, Hint: "fix " + id}
}

func TestOKAndVersion(t *testing.T) {
	f := &fakeExec{run: okOut("tool v1.2.3\n")}
	res := Run(context.Background(), []Check{chk("a", true)}, Options{Executor: f, Dir: t.TempDir()})
	if got := res[0]; got.Status != StatusOK || got.Version != "v1.2.3" || got.Hint != "fix a" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestMissingBrokenAndOthersContinue(t *testing.T) {
	f := &fakeExec{
		look: func(file string) (string, error) {
			switch file {
			case "missing":
				return "", &exec.Error{Name: file, Err: exec.ErrNotFound}
			case "dot":
				return "", &exec.Error{Name: file, Err: exec.ErrDot}
			case "lookfail":
				return "", errors.New("permission denied")
			}
			return "/fake/" + file, nil
		},
		run: func(_ context.Context, path string, _, _ []string, _ string) (Output, error) {
			switch path {
			case "/fake/exit":
				return Output{Stderr: "boom happened\nmore"}, &exec.ExitError{}
			case "/fake/badparse":
				return Output{Stdout: "garbage"}, nil
			case "/fake/panic":
				panic("kaboom")
			}
			return Output{Stdout: "x v9"}, nil
		},
	}
	checks := []Check{chk("missing", true), chk("dot", true), chk("lookfail", false), chk("exit", true), chk("badparse", false), chk("panic", false), chk("good", true)}
	res := Run(context.Background(), checks, Options{Executor: f, Dir: t.TempDir()})
	want := []Status{StatusMissing, StatusBroken, StatusBroken, StatusBroken, StatusBroken, StatusBroken, StatusOK}
	for i, w := range want {
		if res[i].Status != w {
			t.Errorf("%s: status %s, want %s (%+v)", checks[i].ID, res[i].Status, w, res[i])
		}
	}
	if res[0].Detail != "missing not found on PATH" {
		t.Errorf("missing detail should name the program: %q", res[0].Detail)
	}
	if !strings.Contains(res[1].Detail, "current directory") {
		t.Errorf("ErrDot detail: %q", res[1].Detail)
	}
	if !strings.Contains(res[3].Detail, "boom happened") || strings.Contains(res[3].Detail, "more") {
		t.Errorf("exit detail should hold first line only: %q", res[3].Detail)
	}
	if !strings.Contains(res[4].Detail, "garbage") {
		t.Errorf("badparse detail: %q", res[4].Detail)
	}
	if !strings.Contains(res[5].Detail, "internal error") {
		t.Errorf("panic detail: %q", res[5].Detail)
	}
	if res[6].Version != "v9" {
		t.Errorf("good check must still run: %+v", res[6])
	}
}

func TestTimeout(t *testing.T) {
	f := &fakeExec{run: func(ctx context.Context, _ string, _, _ []string, _ string) (Output, error) {
		<-ctx.Done()
		return Output{}, ctx.Err()
	}}
	c := chk("slow", true)
	c.Timeout = 30 * time.Millisecond
	start := time.Now()
	res := Run(context.Background(), []Check{c}, Options{Executor: f, Dir: t.TempDir()})
	if res[0].Status != StatusTimedOut {
		t.Fatalf("status %s, want timed_out", res[0].Status)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout was not enforced")
	}
}

func TestDefaultTimeoutApplies(t *testing.T) {
	f := &fakeExec{run: func(ctx context.Context, _ string, _, _ []string, _ string) (Output, error) {
		<-ctx.Done()
		return Output{}, ctx.Err()
	}}
	res := Run(context.Background(), []Check{chk("a", false)}, Options{Executor: f, DefaultTimeout: 20 * time.Millisecond, Dir: t.TempDir()})
	if res[0].Status != StatusTimedOut {
		t.Fatalf("status %s", res[0].Status)
	}
}

func TestCancelBeforeAndDuringRun(t *testing.T) {
	f := &fakeExec{run: func(ctx context.Context, _ string, _, _ []string, _ string) (Output, error) {
		<-ctx.Done()
		return Output{}, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, r := range Run(ctx, []Check{chk("a", true), chk("b", true)}, Options{Executor: f, Dir: t.TempDir()}) {
		if r.Status != StatusNotChecked || r.Detail != "canceled" {
			t.Errorf("pre-canceled: %+v", r)
		}
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel2() }()
	res := Run(ctx2, []Check{chk("a", true), chk("b", true)}, Options{Executor: f, DefaultTimeout: 5 * time.Second, Dir: t.TempDir()})
	for _, r := range res {
		if r.Status != StatusNotChecked {
			t.Errorf("mid-run cancel must be not_checked, not timed_out: %+v", r)
		}
	}
}

func TestParallelismBoundedAndOrderStable(t *testing.T) {
	f := &fakeExec{run: func(_ context.Context, path string, _, _ []string, _ string) (Output, error) {
		var i int
		fmt.Sscanf(path, "/fake/c%d", &i)
		time.Sleep(time.Duration(10-i) * 5 * time.Millisecond) // later checks finish first
		return Output{Stdout: "v1"}, nil
	}}
	var checks []Check
	for i := 0; i < 10; i++ {
		checks = append(checks, chk(fmt.Sprintf("c%d", i), false))
	}
	res := Run(context.Background(), checks, Options{Executor: f, Parallelism: 3, Dir: t.TempDir()})
	if m := f.max.Load(); m > 3 || m < 2 {
		t.Errorf("max concurrency %d, want 2..3", m)
	}
	for i, r := range res {
		if r.ID != fmt.Sprintf("c%d", i) || r.Status != StatusOK {
			t.Errorf("result %d out of order or failed: %+v", i, r)
		}
	}
}

func TestSlowFlag(t *testing.T) {
	f := &fakeExec{run: func(context.Context, string, []string, []string, string) (Output, error) {
		time.Sleep(30 * time.Millisecond)
		return Output{Stdout: "v1"}, nil
	}}
	res := Run(context.Background(), []Check{chk("a", false)}, Options{Executor: f, SlowAfter: 10 * time.Millisecond, Dir: t.TempDir()})
	if res[0].Status != StatusOK || !res[0].Slow {
		t.Fatalf("want OK and slow: %+v", res[0])
	}
}

func TestSafeEnvAndDirPassedToTools(t *testing.T) {
	f := &fakeExec{run: okOut("v1")}
	dir := t.TempDir()
	Run(context.Background(), []Check{chk("a", false)}, Options{Executor: f, Env: []string{"PATH=/bin", "gotoolchain=auto"}, Dir: dir})
	v, _ := f.envs.Load("/fake/a")
	env := v.([]string)
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, want := range []string{"\nGOTOOLCHAIN=local\n", "\nRUSTUP_AUTO_INSTALL=0\n", "\nPATH=/bin\n", "\nCOREPACK_ENABLE_NETWORK=0\n"} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q in %v", want, env)
		}
	}
	if strings.Contains(strings.ToLower(joined), "gotoolchain=auto") {
		t.Errorf("old GOTOOLCHAIN not removed: %v", env)
	}
}

func TestEmptyChecks(t *testing.T) {
	if res := Run(context.Background(), nil, Options{Executor: &fakeExec{}}); len(res) != 0 {
		t.Fatalf("got %v", res)
	}
}

func TestNilParserIsBrokenNotPanic(t *testing.T) {
	c := chk("a", true)
	c.Parse = nil
	res := Run(context.Background(), []Check{c}, Options{Executor: &fakeExec{run: okOut("v1")}, Dir: t.TempDir()})
	if res[0].Status != StatusBroken || !strings.Contains(res[0].Detail, "no parser") {
		t.Fatalf("%+v", res[0])
	}
}

func TestEmptyDirOptionUsesFreshTempDirNotCwd(t *testing.T) {
	var seen string
	f := &fakeExec{run: func(_ context.Context, _ string, _, _ []string, dir string) (Output, error) {
		seen = dir
		return Output{Stdout: "v1"}, nil
	}}
	Run(context.Background(), []Check{chk("a", false)}, Options{Executor: f})
	cwd, _ := os.Getwd()
	if seen == "" || seen == cwd {
		t.Fatalf("tool dir %q must be a temp dir, not the cwd %q", seen, cwd)
	}
	if _, err := os.Stat(seen); err == nil {
		t.Errorf("temp dir %q should be removed after the run", seen)
	}
}

func TestRejectPathSkipsRunningAndOthersContinue(t *testing.T) {
	var ran []string
	var mu sync.Mutex
	f := &fakeExec{run: func(_ context.Context, path string, _, _ []string, _ string) (Output, error) {
		mu.Lock()
		ran = append(ran, path)
		mu.Unlock()
		return Output{Stdout: "v1"}, nil
	}}
	guarded := chk("stub", true)
	guarded.RejectPath = func(path string) string {
		if path == "/fake/stub" {
			return "placeholder, not run"
		}
		return ""
	}
	allowed := chk("fine", true)
	allowed.RejectPath = guarded.RejectPath
	res := Run(context.Background(), []Check{guarded, allowed}, Options{Executor: f, Dir: t.TempDir()})
	if res[0].Status != StatusNotChecked || res[0].Detail != "placeholder, not run" {
		t.Errorf("guarded: %+v", res[0])
	}
	if res[1].Status != StatusOK {
		t.Errorf("unguarded check must still run: %+v", res[1])
	}
	if len(ran) != 1 || ran[0] != "/fake/fine" {
		t.Errorf("only the allowed program may run, ran %v", ran)
	}
}
