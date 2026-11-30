package env

// System is the seam between probes and the real machine, so tests can fake
// every platform. Everything platform specific lives behind Native.
type System interface {
	GOOS() string
	GOARCH() string
	Getenv(key string) string
	ReadFile(path string) ([]byte, error) // small files only; the host caps the size
	Exists(path string) bool
	Stat(path string) FileState // existence and runnability, without running anything
	SameFile(a, b string) bool  // both paths name the same file (symlink, repeated PATH entry)
	HomeDir() string            // replaced by "~" in every reported path
	DevToolsInstalled() bool    // macOS developer tools confirmed (true on other systems)
	Getwd() (string, error)     // the current folder; never printed
	Native() Native
}

// FileState describes a path on disk.
type FileState struct {
	Exists     bool
	Dir        bool
	Executable bool // a regular file with an execute bit (Unix) or any file (Windows)
}

// Native holds facts only the operating system API can give. Empty or nil
// means the host could not tell. Values come from fixed system calls or fixed
// system programs, never from a program found on PATH.
type Native struct {
	OSVersion     string // Windows: 10.0.26200; macOS: 15.1; Linux: kernel release
	Distro        string // Windows: Windows 11; macOS: macOS; Linux: left empty (os-release is read by the probe)
	Machine       string // amd64, arm64, 386 or arm: the machine, not the build
	ParentProcess string // file name of the parent process
	Elevated      *bool
	CodePage      uint32 // Windows console output code page (0 = no console)
}
