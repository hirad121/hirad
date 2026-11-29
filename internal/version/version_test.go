package version

import (
	"runtime"
	"strings"
	"testing"
)

func TestStringHasBuildInfo(t *testing.T) {
	s := String()
	for _, want := range []string{"hirad ", Version, runtime.GOOS + "/" + runtime.GOARCH} {
		if !strings.Contains(s, want) {
			t.Errorf("String() = %q, missing %q", s, want)
		}
	}
}
