package check

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Output is what a finished command printed.
type Output struct {
	Stdout    string
	Stderr    string
	Truncated bool // output exceeded the limit and was cut
	ExitCode  int  // exit code when the process ran and exited non-zero; 0 otherwise
}

// Executor abstracts process execution so the runner can be tested with fakes.
type Executor interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, path string, args, env []string, dir string) (Output, error)
}

// DefaultOutputLimit caps captured output per stream.
const DefaultOutputLimit = 64 * 1024

// waitDelay bounds how long we wait for output pipes after a process is killed
// (a grandchild can keep a pipe open).
const waitDelay = 500 * time.Millisecond

// OSExecutor runs real processes. It never overrides exec.ErrDot: a program
// found only in the current directory is rejected by LookPath.
type OSExecutor struct {
	OutputLimit int64 // 0 means DefaultOutputLimit
}

// LookPath finds file on PATH.
func (OSExecutor) LookPath(file string) (string, error) { return exec.LookPath(file) }

// Run starts path with args in dir with exactly env, no stdin, and returns
// when it exits, ctx ends (the process is killed) or output pipes close.
func (e OSExecutor) Run(ctx context.Context, path string, args, env []string, dir string) (Output, error) {
	limit := e.OutputLimit
	if limit <= 0 {
		limit = DefaultOutputLimit
	}
	var stdout, stderr limitedBuffer
	stdout.max, stderr.max = limit, limit

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	configureKill(cmd)

	err := cmd.Run()
	out := Output{
		Stdout:    stdout.buf.String(),
		Stderr:    stderr.buf.String(),
		Truncated: stdout.truncated || stderr.truncated,
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		out.ExitCode = exitErr.ExitCode()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return out, ctxErr
	}
	return out, err
}

// limitedBuffer keeps at most max bytes and silently drops the rest, so a noisy
// tool can neither exhaust memory nor block on a full pipe.
type limitedBuffer struct {
	buf       bytes.Buffer
	max       int64
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - int64(b.buf.Len()); room > 0 {
		n := int64(len(p))
		if n > room {
			n = room
			b.truncated = true
		}
		b.buf.Write(p[:n])
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

// childEnv are set for every check so version probes can never download or
// install anything (Go toolchain switching, rustup, Corepack). Evidence:
// notes/VERIFIED_FACTS.md.
var childEnv = map[string]string{
	"GOTOOLCHAIN":                     "local",
	"RUSTUP_AUTO_INSTALL":             "0",
	"COREPACK_ENABLE_NETWORK":         "0",
	"COREPACK_ENABLE_STRICT":          "0",
	"COREPACK_ENABLE_DOWNLOAD_PROMPT": "0",
	"COREPACK_ENABLE_AUTO_PIN":        "0",
}

// SafeEnv returns base with the child-environment overrides applied. Variable
// names are matched case-insensitively (Windows).
func SafeEnv(base []string) []string {
	out := make([]string, 0, len(base)+len(childEnv))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		overridden := false
		for k := range childEnv {
			if strings.EqualFold(name, k) {
				overridden = true
				break
			}
		}
		if !overridden {
			out = append(out, kv)
		}
	}
	keys := make([]string, 0, len(childEnv))
	for k := range childEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+childEnv[k])
	}
	return out
}

// isDeadline reports whether err came from a context deadline.
func isDeadline(err error) bool { return errors.Is(err, context.DeadlineExceeded) }
