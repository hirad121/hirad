package check

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess is not a real test: the tests below re-run the test binary
// as a fake tool. It only acts when HIRAD_HELPER is set.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("HIRAD_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		fmt.Println("faketool v1.2.3")
	case "stderr":
		fmt.Fprintln(os.Stderr, "faketool v4.5.6")
	case "fail":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(7)
	case "sleep":
		time.Sleep(30 * time.Second)
	case "spawn": // starts a grandchild sleeper, prints its pid, then sleeps itself
		exe, _ := os.Executable()
		child := exec.Command(exe, "-test.run=^TestHelperProcess$")
		child.Env = append(os.Environ(), "HIRAD_HELPER=sleep")
		if err := child.Start(); err != nil {
			os.Exit(9)
		}
		fmt.Println(child.Process.Pid)
		time.Sleep(30 * time.Second)
	case "big":
		chunk := strings.Repeat("x", 4096)
		for i := 0; i < 256; i++ { // 1 MiB
			fmt.Print(chunk)
		}
	case "env":
		wd, _ := os.Getwd()
		fmt.Printf("%s|%s|%s\n", os.Getenv("GOTOOLCHAIN"), os.Getenv("HIRAD_SECRET_CHECK"), wd)
	}
	os.Exit(0)
}

func helper(t *testing.T, mode string, extra ...string) (path string, args, env []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env = append(SafeEnv(os.Environ()), "HIRAD_HELPER="+mode)
	return exe, []string{"-test.run=^TestHelperProcess$"}, append(env, extra...)
}

func TestOSExecutorRunsAndCapturesBothStreams(t *testing.T) {
	for _, tc := range []struct{ mode, stdout, stderr string }{
		{"ok", "faketool v1.2.3", ""},
		{"stderr", "", "faketool v4.5.6"},
	} {
		path, args, env := helper(t, tc.mode)
		out, err := OSExecutor{}.Run(context.Background(), path, args, env, t.TempDir())
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if !strings.Contains(out.Stdout, tc.stdout) || !strings.Contains(out.Stderr, tc.stderr) {
			t.Errorf("%s: stdout %q stderr %q", tc.mode, out.Stdout, out.Stderr)
		}
	}
}

func TestOSExecutorNonZeroExit(t *testing.T) {
	path, args, env := helper(t, "fail")
	out, err := OSExecutor{}.Run(context.Background(), path, args, env, t.TempDir())
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("want exit code 7, got %v", err)
	}
	if !strings.Contains(out.Stderr, "boom") {
		t.Errorf("stderr %q", out.Stderr)
	}
}

func TestOSExecutorTimeoutKillsProcess(t *testing.T) {
	path, args, env := helper(t, "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := OSExecutor{}.Run(ctx, path, args, env, t.TempDir())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("process was not stopped promptly")
	}
}

func TestOSExecutorOutputLimit(t *testing.T) {
	path, args, env := helper(t, "big")
	out, err := OSExecutor{OutputLimit: 1024}.Run(context.Background(), path, args, env, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stdout) != 1024 || !out.Truncated {
		t.Fatalf("stdout len %d truncated %v, want 1024 and true", len(out.Stdout), out.Truncated)
	}
}

func TestOSExecutorEnvAndDirAreExact(t *testing.T) {
	path, args, env := helper(t, "env")    // env is built before the variable below exists
	t.Setenv("HIRAD_SECRET_CHECK", "leak") // set in the parent only: must NOT reach the child
	dir := t.TempDir()
	out, err := OSExecutor{}.Run(context.Background(), path, args, env, dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.TrimSpace(out.Stdout), "|")
	if len(parts) != 3 {
		t.Fatalf("output %q", out.Stdout)
	}
	if parts[0] != "local" {
		t.Errorf("GOTOOLCHAIN in child = %q, want local", parts[0])
	}
	if parts[1] != "" {
		t.Errorf("variable not in env slice leaked to child: %q", parts[1])
	}
	a, errA := os.Stat(parts[2])
	b, errB := os.Stat(dir)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("child cwd %q is not %q", parts[2], dir)
	}
}

func TestOSExecutorLookPathMissing(t *testing.T) {
	_, err := OSExecutor{}.LookPath("hirad-definitely-not-installed-xyz")
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// End to end: real executor, real process, runner and parser together.
func TestRunWithRealExecutor(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	lookup := lookupFunc(func(string) (string, error) { return exe, nil })
	c := Check{ID: "fake", Name: "fake", Group: "core", Required: true, Program: "fake",
		Args: []string{"-test.run=^TestHelperProcess$"}, Parse: parseWord}
	res := Run(context.Background(), []Check{c}, Options{
		Executor: lookup,
		Env:      append(os.Environ(), "HIRAD_HELPER=ok"),
		Dir:      t.TempDir(),
	})
	if res[0].Status != StatusOK || res[0].Version != "v1.2.3" {
		t.Fatalf("%+v", res[0])
	}
}

// lookupFunc wraps OSExecutor with a custom LookPath.
type lookupFunc func(string) (string, error)

func (l lookupFunc) LookPath(f string) (string, error) { return l(f) }
func (lookupFunc) Run(ctx context.Context, p string, a, e []string, d string) (Output, error) {
	return OSExecutor{}.Run(ctx, p, a, e, d)
}
