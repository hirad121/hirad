package env

import (
	"context"
	"strings"
	"time"
)

// Limits that keep a hostile or broken PATH from costing time or memory.
const (
	maxPathEntries = 512
	maxHitsPerTool = 16
)

// walkTimeout caps the whole PATH walk: an unreachable network drive can hang
// a file system call, and Go cannot cancel one.
var walkTimeout = 5 * time.Second

// defaultPathExt is what Windows uses when PATHEXT is unset.
const defaultPathExt = ".COM;.EXE;.BAT;.CMD"

type hit struct{ path, class string }

// pathEntries splits PATH and counts what is never searched: empty entries
// (often a stray semicolon), relative entries (a program in the current folder
// could run) and network (UNC) entries (an offline share can hang).
func pathEntries(sys System) (dirs []string, empty, relative, network int) {
	goos := sys.GOOS()
	sep := ":"
	if goos == "windows" {
		sep = ";"
	}
	raw := sys.Getenv("PATH")
	if raw == "" {
		return nil, 0, 0, 0
	}
	for _, d := range strings.Split(raw, sep) {
		d = strings.TrimSpace(strings.Trim(strings.TrimSpace(d), `"`))
		switch {
		case d == "":
			empty++
		case !isAbs(goos, d):
			relative++
		case goos == "windows" && isUNC(d):
			network++
		default:
			dirs = append(dirs, d)
		}
	}
	return dirs, empty, relative, network
}

func isAbs(goos, d string) bool {
	if goos == "windows" {
		if len(d) >= 3 && isLetter(d[0]) && d[1] == ':' && (d[2] == '\\' || d[2] == '/') {
			return true
		}
		return strings.HasPrefix(d, `\\`) // UNC and \\?\ extended paths
	}
	return strings.HasPrefix(d, "/")
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// isUNC is a network path (\\server\share), not a local \\?\ or \\.\ path.
func isUNC(d string) bool {
	return strings.HasPrefix(d, `\\`) && !strings.HasPrefix(d, `\\?\`) && !strings.HasPrefix(d, `\\.\`)
}

func joinPath(goos, dir, name string) string {
	if goos == "windows" {
		return strings.TrimRight(dir, `\/`) + `\` + name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

// pathExts returns the extensions Windows tries, in order, lower-cased.
func pathExts(sys System) []string {
	raw := sys.Getenv("PATHEXT")
	if raw == "" {
		raw = defaultPathExt
	}
	var exts []string
	for _, e := range strings.Split(raw, ";") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || len(exts) >= 8 {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		exts = append(exts, e)
	}
	return exts
}

// scanPath finds every distinct file named like each tool, in PATH order. Per
// directory only the first matching extension counts (like cmd.exe). It never
// searches the current directory.
func scanPath(sys System, dirs, tools []string) map[string][]hit {
	goos := sys.GOOS()
	var exts []string
	if goos == "windows" {
		exts = pathExts(sys)
	} else {
		exts = []string{""}
	}
	if len(dirs) > maxPathEntries {
		dirs = dirs[:maxPathEntries]
	}
	found := make(map[string][]hit, len(tools))
	for _, tool := range tools {
		var hits []hit
	dirLoop:
		for _, d := range dirs {
			for _, ext := range exts {
				p := joinPath(goos, d, tool+ext)
				st := sys.Stat(p)
				if !st.Exists || st.Dir || !st.Executable {
					continue
				}
				for _, h := range hits {
					if h.path == p || sys.SameFile(h.path, p) {
						continue dirLoop
					}
				}
				hits = append(hits, hit{path: p, class: classify(goos, tool, p)})
				if len(hits) >= maxHitsPerTool {
					break dirLoop
				}
				continue dirLoop
			}
		}
		found[tool] = hits
	}
	return found
}

// scanPathTimed runs scanPath with a wall-clock cap. ok is false when the walk
// did not finish (the goroutine is abandoned; the process is about to exit).
func scanPathTimed(ctx context.Context, sys System, dirs, tools []string) (map[string][]hit, bool) {
	done := make(chan map[string][]hit, 1)
	go func() { done <- scanPath(sys, dirs, tools) }()
	timer := time.NewTimer(walkTimeout)
	defer timer.Stop()
	select {
	case found := <-done:
		return found, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, false
}
