// Package version holds build metadata, set at build time with -ldflags.
package version

import (
	"fmt"
	"runtime"
)

// Set with: -ldflags "-X github.com/hirad121/hirad/internal/version.Version=1.2.3 ..."
var (
	Version = "dev"
	Commit  = "unknown"
	Date    = "unknown"
)

// String returns one human-readable line describing this build.
func String() string {
	return fmt.Sprintf("hirad %s (commit %s, built %s, %s, %s/%s)",
		Version, Commit, Date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}
