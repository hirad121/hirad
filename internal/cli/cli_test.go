package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestHelpVariants(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"-h"}, {"--help"}} {
		code, out, errOut := runCLI(args...)
		if code != ExitOK {
			t.Errorf("%v: exit %d, want %d", args, code, ExitOK)
		}
		if !strings.Contains(out, "Usage:") || !strings.Contains(out, "Examples:") {
			t.Errorf("%v: help missing Usage/Examples: %q", args, out)
		}
		if errOut != "" {
			t.Errorf("%v: unexpected stderr %q", args, errOut)
		}
	}
}

func TestVersionVariants(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		code, out, errOut := runCLI(args...)
		if code != ExitOK {
			t.Errorf("%v: exit %d, want %d", args, code, ExitOK)
		}
		if !strings.HasPrefix(out, "hirad ") || strings.Count(out, "\n") != 1 {
			t.Errorf("%v: bad version output %q", args, out)
		}
		if errOut != "" {
			t.Errorf("%v: unexpected stderr %q", args, errOut)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{"nope"},
		{"version", "extra"},
		{"--version", "extra"},
		{"help", "extra"},
		{"--bogus"},
		{""},
	}
	for _, args := range cases {
		code, out, errOut := runCLI(args...)
		if code != ExitUsage {
			t.Errorf("%q: exit %d, want %d", args, code, ExitUsage)
		}
		if out != "" {
			t.Errorf("%q: errors must not go to stdout, got %q", args, out)
		}
		if !strings.Contains(errOut, "hirad help") {
			t.Errorf("%q: stderr should say how to fix: %q", args, errOut)
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteFailureIsInternalError(t *testing.T) {
	var errb bytes.Buffer
	if code := Run(context.Background(), []string{"version"}, failWriter{}, &errb); code != ExitInternal {
		t.Errorf("exit %d, want %d", code, ExitInternal)
	}
	if !strings.Contains(errb.String(), "cannot write output") {
		t.Errorf("stderr %q", errb.String())
	}
	errb.Reset()
	if code := Run(context.Background(), []string{"help"}, failWriter{}, &errb); code != ExitInternal {
		t.Errorf("help: exit %d, want %d", code, ExitInternal)
	}
}
