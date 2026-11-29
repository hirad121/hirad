package env

import (
	"io"
	"os"
	"runtime"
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

func boolPtr(b bool) *bool { return &b }
