//go:build !windows

package check

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool {
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		// Field 3 is the state; a zombie (Z) is dead, only waiting to be reaped.
		if i := strings.LastIndex(string(b), ") "); i >= 0 && len(b) > i+2 {
			return b[i+2] != 'Z'
		}
	}
	return syscall.Kill(pid, 0) == nil
}

func TestTimeoutKillsGrandchildren(t *testing.T) {
	path, args, env := helper(t, "spawn")
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, err := OSExecutor{}.Run(ctx, path, args, env, t.TempDir())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %s: pipes stayed open", time.Since(start))
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(out.Stdout))
	if convErr != nil {
		t.Fatalf("grandchild pid not printed: %q", out.Stdout)
	}
	deadline := time.Now().Add(3 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if alive(pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("grandchild %d survived the timeout", pid)
	}
}
