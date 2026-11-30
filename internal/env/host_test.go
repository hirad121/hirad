package env

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Host is the one part the fakes cannot cover: real files on the real OS.
func TestHostFileProbes(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mode os.FileMode, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	h := Host{}
	run := write("run", 0o755, "x")
	plain := write("plain", 0o644, "x")
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	if st := h.Stat(run); !st.Exists || st.Dir || !st.Executable {
		t.Errorf("run: %+v", st)
	}
	if st := h.Stat(sub); !st.Exists || !st.Dir {
		t.Errorf("dir: %+v", st)
	}
	if st := h.Stat(filepath.Join(dir, "missing")); st.Exists {
		t.Errorf("missing: %+v", st)
	}
	st := h.Stat(plain)
	if !st.Exists || st.Dir {
		t.Errorf("plain: %+v", st)
	}
	if runtime.GOOS == "windows" {
		if !st.Executable {
			t.Error("on Windows any file counts; the extension decides")
		}
	} else {
		if st.Executable {
			t.Error("a file without an execute bit is not runnable")
		}
		link := filepath.Join(dir, "link")
		if err := os.Symlink(run, link); err != nil {
			t.Fatal(err)
		}
		if st := h.Stat(link); !st.Exists || !st.Executable {
			t.Errorf("symlink to a program: %+v", st)
		}
		if !h.SameFile(run, link) || h.SameFile(run, plain) {
			t.Error("SameFile through a symlink")
		}
		dangling := filepath.Join(dir, "dangling")
		if err := os.Symlink(filepath.Join(dir, "gone"), dangling); err != nil {
			t.Fatal(err)
		}
		if st := h.Stat(dangling); st.Exists {
			t.Errorf("dangling symlink must not be runnable: %+v", st)
		}
	}
	if h.SameFile(run, filepath.Join(dir, "missing")) {
		t.Error("a missing file is not the same file")
	}
	if !h.Exists(run) || h.Exists(filepath.Join(dir, "missing")) {
		t.Error("Exists")
	}
}

func TestHostReadFileIsCapped(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(p, []byte(strings.Repeat("a", 200*1024)), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Host{}.ReadFile(p)
	if err != nil || len(b) != maxReadFile {
		t.Errorf("len %d err %v, want %d", len(b), err, maxReadFile)
	}
	if _, err := (Host{}).ReadFile(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("a missing file is an error")
	}
}

func TestHostBasics(t *testing.T) {
	h := Host{}
	t.Setenv("HIRAD_TEST_VAR", "v1")
	if h.Getenv("HIRAD_TEST_VAR") != "v1" || h.GOOS() != runtime.GOOS || h.GOARCH() != runtime.GOARCH {
		t.Error("Getenv/GOOS/GOARCH")
	}
	if runtime.GOOS != "darwin" && !h.DevToolsInstalled() {
		t.Error("developer tools only matter on macOS; elsewhere true")
	}
	if home := h.HomeDir(); home != "" && !filepath.IsAbs(home) {
		t.Errorf("home %q", home)
	}
}
