package env

import (
	"runtime"
	"strings"
)

func goarch() string { return runtime.GOARCH }

// darwinMachine derives the machine from the build architecture: an arm64
// build runs on Apple Silicon; an amd64 build runs on Intel unless Rosetta
// translates it (Rosetta exists only on Apple Silicon).
func darwinMachine(goarch string, translated bool) string {
	switch {
	case goarch == "arm64":
		return "arm64"
	case goarch == "amd64" && translated:
		return "arm64"
	case goarch == "amd64":
		return "amd64"
	}
	return ""
}

// baseName returns the last element of a Unix or Windows path.
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
