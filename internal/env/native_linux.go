//go:build linux

package env

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// Native reads /proc and uname: no program is started.
func (h Host) Native() Native {
	n := Native{Elevated: boolPtr(os.Geteuid() == 0)}
	if b, err := h.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		n.OSVersion = strings.TrimSpace(string(b))
	}
	var u syscall.Utsname
	if syscall.Uname(&u) == nil {
		var m []byte
		for _, c := range u.Machine {
			if c == 0 {
				break
			}
			m = append(m, byte(c))
		}
		n.Machine = unameMachineName(string(m))
	}
	if b, err := h.ReadFile(fmt.Sprintf("/proc/%d/comm", os.Getppid())); err == nil {
		n.ParentProcess = strings.TrimSpace(string(b))
	}
	return n
}
