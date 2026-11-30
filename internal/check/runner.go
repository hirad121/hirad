package check

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Defaults for Options.
const (
	DefaultParallelism = 4
	DefaultTimeout     = 10 * time.Second
	DefaultSlowAfter   = 2 * time.Second
)

// Options configures Run. The zero value is usable.
type Options struct {
	Executor       Executor      // default: OSExecutor{}
	Parallelism    int           // max checks at once; default DefaultParallelism
	DefaultTimeout time.Duration // per check when Check.Timeout is 0
	SlowAfter      time.Duration // OK checks slower than this set Result.Slow
	Env            []string      // base environment; default os.Environ()
	Dir            string        // working directory for tools; default: a fresh empty temp dir
}

// Run executes every check and returns one Result per check, in the same
// order as checks. One failing check never stops the others. If ctx is
// canceled, unfinished checks report StatusNotChecked.
func Run(ctx context.Context, checks []Check, opts Options) []Result {
	if opts.Executor == nil {
		opts.Executor = OSExecutor{}
	}
	if opts.Parallelism <= 0 {
		opts.Parallelism = DefaultParallelism
	}
	if opts.DefaultTimeout <= 0 {
		opts.DefaultTimeout = DefaultTimeout
	}
	if opts.SlowAfter <= 0 {
		opts.SlowAfter = DefaultSlowAfter
	}
	if opts.Env == nil {
		opts.Env = os.Environ()
	}
	env := SafeEnv(opts.Env)

	dir := opts.Dir
	if dir == "" {
		// An empty directory keeps project files (go.mod, rust-toolchain.toml,
		// package.json) from changing how a tool behaves.
		tmp, err := os.MkdirTemp("", "hirad-check-")
		if err != nil {
			dir = os.TempDir() // never fall back to the current (project) directory
		} else {
			dir = tmp
			defer os.RemoveAll(tmp)
		}
	}

	results := make([]Result, len(checks))
	sem := make(chan struct{}, opts.Parallelism)
	var wg sync.WaitGroup
	for i := range checks {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = runOne(ctx, checks[i], opts, env, dir)
		}(i)
	}
	wg.Wait()
	return results
}

func runOne(ctx context.Context, c Check, opts Options, env []string, dir string) (res Result) {
	res = Result{ID: c.ID, Name: c.Name, Group: c.Group, Required: c.Required, Hint: c.Hint}
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			res.Status, res.Version = StatusBroken, ""
			res.Detail = fmt.Sprintf("internal error: %v", r)
		}
		res.Duration = time.Since(start)
		res.Slow = res.Status == StatusOK && res.Duration > opts.SlowAfter
	}()

	if ctx.Err() != nil {
		return notChecked(res, "canceled")
	}

	path, err := opts.Executor.LookPath(c.Program)
	switch {
	case err == nil:
	case errors.Is(err, exec.ErrDot):
		res.Status, res.Detail = StatusBroken, "refused: only found in the current directory; run hirad from another folder"
		return res
	case errors.Is(err, exec.ErrNotFound):
		res.Status, res.Detail = StatusMissing, c.Program+" not found on PATH"
		return res
	default:
		res.Status, res.Detail = StatusBroken, "cannot locate: "+Snippet(err.Error())
		return res
	}

	if c.RejectPath != nil {
		if reason := c.RejectPath(path); reason != "" {
			return notChecked(res, reason)
		}
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = opts.DefaultTimeout
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	runEnv := env
	if len(c.Env) > 0 {
		runEnv = append(append([]string(nil), env...), c.Env...)
	}
	out, err := opts.Executor.Run(tctx, path, c.Args, runEnv, dir)
	if err != nil && acceptedExit(err, c.AcceptExit) {
		err = nil
	}
	if err != nil {
		switch {
		case ctx.Err() != nil: // the whole run was canceled, not just this check
			return notChecked(res, "canceled")
		case isDeadline(err) || tctx.Err() != nil:
			res.Status, res.Detail = StatusTimedOut, fmt.Sprintf("no answer within %s", timeout)
		default:
			res.Status = StatusBroken
			res.Detail = failureDetail(err, out)
		}
		return res
	}

	var (
		version string
		perr    error
	)
	switch {
	case c.ParseOutput != nil:
		version, perr = c.ParseOutput(out)
	case c.Parse != nil:
		version, perr = c.Parse(out.Stdout + "\n" + out.Stderr)
	default:
		res.Status, res.Detail = StatusBroken, "internal error: check has no parser"
		return res
	}
	if perr != nil {
		res.Status = StatusBroken
		res.Detail = "unexpected output: " + Snippet(out.Stdout+"\n"+out.Stderr)
		return res
	}
	res.Status, res.Version = StatusOK, version
	return res
}

// acceptedExit reports whether err is an exit with a code listed in accept. Any
// error type with an ExitCode method counts (*exec.ExitError, test doubles).
func acceptedExit(err error, accept []int) bool {
	var ee interface{ ExitCode() int }
	if len(accept) == 0 || !errors.As(err, &ee) {
		return false
	}
	for _, c := range accept {
		if ee.ExitCode() == c {
			return true
		}
	}
	return false
}

func notChecked(res Result, why string) Result {
	res.Status, res.Detail = StatusNotChecked, why
	return res
}

func failureDetail(err error, out Output) string {
	var exitErr *exec.ExitError
	msg := Snippet(err.Error())
	if errors.As(err, &exitErr) {
		msg = fmt.Sprintf("exited with code %d", exitErr.ExitCode())
	}
	if s := Snippet(out.Stderr + "\n" + out.Stdout); s != "" {
		msg += ": " + s
	}
	return msg
}
