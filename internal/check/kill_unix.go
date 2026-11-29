//go:build !windows

package check

import (
	"os/exec"
	"syscall"
)

// configureKill puts the tool in its own process group and, when the context
// ends, kills the whole group, so grandchildren (shell wrappers) cannot outlive
// a timeout or Ctrl+C.
func configureKill(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
