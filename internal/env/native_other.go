//go:build !windows && !darwin && !linux

package env

import "os"

// Native on an unsupported platform reports only what the standard library knows.
func (Host) Native() Native {
	return Native{Elevated: boolPtr(os.Geteuid() == 0)}
}
