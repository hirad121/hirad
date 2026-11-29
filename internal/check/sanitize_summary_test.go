package check

import (
	"runtime"
	"strings"
	"testing"
)

func TestSnippet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cases := []struct{ name, in, want string }{
		{"first non-empty line", "\n\n  hello   world \nsecond", "hello world"},
		{"home redacted", "pip 1 from " + home + "/lib/x", "pip 1 from ~/lib/x"},
		{"control chars", "a\x1b[31mb\tc", "a [31mb c"},
		{"empty", "  \n ", ""},
	}
	for _, c := range cases {
		if got := Snippet(c.in); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	long := Snippet(strings.Repeat("é", 500))
	if r := []rune(long); len(r) != maxSnippetRunes+3 || !strings.HasSuffix(long, "...") {
		t.Errorf("long snippet length %d", len(r))
	}
	if runtime.GOOS == "windows" {
		if got := Snippet(strings.ToUpper(home) + `\x`); !strings.HasPrefix(got, "~") {
			t.Errorf("windows case-insensitive redaction failed: %q", got)
		}
	}
}

func TestSnippetNoHomeIsSafe(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if got := Snippet("keep this"); got != "keep this" {
		t.Errorf("got %q", got)
	}
}

func TestSafeEnv(t *testing.T) {
	base := []string{"Path=C:\\x", "GoToolchain=auto", "KEEP=1", "COREPACK_ENABLE_NETWORK=1"}
	env := SafeEnv(base)
	count := map[string]int{}
	vals := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		count[strings.ToUpper(k)]++
		vals[strings.ToUpper(k)] = v
	}
	for k, n := range count {
		if n != 1 {
			t.Errorf("%s appears %d times", k, n)
		}
	}
	for k, v := range childEnv {
		if vals[strings.ToUpper(k)] != v {
			t.Errorf("%s=%q, want %q", k, vals[strings.ToUpper(k)], v)
		}
	}
	if vals["KEEP"] != "1" || vals["PATH"] != `C:\x` {
		t.Errorf("unrelated variables must be kept: %v", env)
	}
	if len(base) != 4 || base[1] != "GoToolchain=auto" {
		t.Errorf("SafeEnv must not modify its input: %v", base)
	}
}

func TestSummarize(t *testing.T) {
	r := func(s Status, req, slow bool) Result { return Result{Status: s, Required: req, Slow: slow} }
	cases := []struct {
		name    string
		in      []Result
		failed  bool
		warn    int
		slowCnt int
	}{
		{"all ok", []Result{r(StatusOK, true, false), r(StatusOK, false, true)}, false, 0, 1},
		{"optional missing is not a warning", []Result{r(StatusOK, true, false), r(StatusMissing, false, false)}, false, 0, 0},
		{"optional broken and timed out warn", []Result{r(StatusBroken, false, false), r(StatusTimedOut, false, false)}, false, 2, 0},
		{"required missing fails", []Result{r(StatusMissing, true, false)}, true, 0, 0},
		{"required broken fails", []Result{r(StatusBroken, true, false)}, true, 0, 0},
		{"required timed out fails", []Result{r(StatusTimedOut, true, false)}, true, 0, 0},
		{"required not checked fails", []Result{r(StatusNotChecked, true, false)}, true, 0, 0},
		{"optional not checked is fine", []Result{r(StatusNotChecked, false, false)}, false, 0, 0},
		{"empty", nil, false, 0, 0},
	}
	for _, c := range cases {
		s := Summarize(c.in)
		if s.Failed != c.failed || s.Warnings != c.warn || s.Slow != c.slowCnt {
			t.Errorf("%s: %+v, want failed=%v warnings=%d slow=%d", c.name, s, c.failed, c.warn, c.slowCnt)
		}
	}
	s := Summarize([]Result{r(StatusOK, true, false), r(StatusMissing, false, false), r(StatusBroken, false, false), r(StatusTimedOut, false, false), r(StatusNotChecked, false, false)})
	if s.OK != 1 || s.Missing != 1 || s.Broken != 1 || s.TimedOut != 1 || s.NotChecked != 1 {
		t.Errorf("counts: %+v", s)
	}
}
