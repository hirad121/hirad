package env

import "runtime"

// Host is the real machine.
type Host struct{}

// GOOS returns the operating system hirad was built for.
func (Host) GOOS() string { return runtime.GOOS }

// GOARCH returns the architecture hirad was built for.
func (Host) GOARCH() string { return runtime.GOARCH }
