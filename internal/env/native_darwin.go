//go:build darwin

package env

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hirad121/hirad/internal/check"
)

// Fixed system programs (never found through PATH, and not the developer-tools
// shims such as /usr/bin/git that can open an install dialog).
const (
	swVersPath = "/usr/bin/sw_vers"
	psPath     = "/bin/ps"
)

// Native uses sysctl plus two fixed system programs.
func (Host) Native() Native {
	n := Native{Distro: "macOS", Elevated: boolPtr(os.Geteuid() == 0)}

	// sysctl.proc_translated is 1 under Rosetta, 0 natively, and absent on Intel.
	translated := false
	if v, err := syscall.SysctlUint32("sysctl.proc_translated"); err == nil && v == 1 {
		translated = true
	}
	n.Machine = darwinMachine(runtime.GOARCH, translated)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := runFixed(ctx, swVersPath, "-productVersion"); err == nil {
		n.OSVersion = strings.TrimSpace(out)
	}
	if out, err := runFixed(ctx, psPath, "-o", "comm=", "-p", strconv.Itoa(os.Getppid())); err == nil {
		n.ParentProcess = baseName(strings.TrimSpace(out))
	}
	return n
}

func runFixed(ctx context.Context, path string, args ...string) (string, error) {
	out, err := check.OSExecutor{OutputLimit: 4096}.Run(ctx, path, args, check.SafeEnv(os.Environ()), os.TempDir())
	return out.Stdout, err
}
