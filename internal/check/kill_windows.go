//go:build windows

package check

import "os/exec"

// configureKill is a no-op on Windows for now: the context kills only the
// direct child. Killing whole process trees (npm.cmd -> node) is tracked in
// notes/PROJECT_STATE.md and is needed before the "web" group.
func configureKill(cmd *exec.Cmd) {}
