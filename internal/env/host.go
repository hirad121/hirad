package env

import (
	"io"
	"os"
	"runtime"

	"github.com/hirad121/hirad/internal/check"
)

// maxReadFile caps ReadFile: it is only used for tiny files under /proc and /etc.
const maxReadFile = 64 * 1024

// Host is the real machine. Native is implemented per platform.
type Host struct{}

// GOOS returns the operating system hirad was built for.
func (Host) GOOS() string { return runtime.GOOS }

// GOARCH returns the architecture hirad was built for.
func (Host) GOARCH() string { return runtime.GOARCH }

// Getenv returns an environment variable.
func (Host) Getenv(key string) string { return os.Getenv(key) }

// ReadFile reads at most 64 KB of a file.
func (Host) ReadFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxReadFile))
}

// Exists reports whether path exists.
func (Host) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Stat looks at path with Lstat first. A path Stat cannot follow is a dangling
// symlink (not runnable) or, on Windows, an App execution alias (counts as a
// file: it is a reparse point Go cannot open).
func (Host) Stat(path string) FileState {
	li, err := os.Lstat(path)
	if err != nil {
		return FileState{}
	}
	fi, err := os.Stat(path)
	if err != nil {
		if runtime.GOOS == "windows" {
			return FileState{Exists: true, Executable: !li.IsDir()}
		}
		return FileState{}
	}
	st := FileState{Exists: true, Dir: fi.IsDir()}
	if runtime.GOOS == "windows" {
		st.Executable = !fi.IsDir()
	} else {
		st.Executable = fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
	}
	return st
}

// SameFile reports whether both paths resolve to one file.
func (Host) SameFile(a, b string) bool {
	ai, err1 := os.Stat(a)
	bi, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ai, bi)
}

// HomeDir returns the user's home directory, or "".
func (Host) HomeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// Getwd returns the current folder.
func (Host) Getwd() (string, error) { return os.Getwd() }

// DevToolsInstalled is only meaningful on macOS; elsewhere it is true.
func (Host) DevToolsInstalled() bool {
	return runtime.GOOS != "darwin" || check.HostDevToolsInstalled()
}

func boolPtr(b bool) *bool { return &b }
