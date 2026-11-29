package env

import "strings"

func collectOS(sys System, n Native) OS {
	o := OS{
		Name:        sys.GOOS(),
		Version:     clean(n.OSVersion, 64),
		Distro:      clean(n.Distro, 64),
		ArchBinary:  sys.GOARCH(),
		ArchMachine: n.Machine,
		WSL:         boolPtr(false),
	}
	if o.ArchMachine != "" {
		o.Translated = boolPtr(emulated(o.ArchBinary, o.ArchMachine))
	}
	if o.Name == "linux" {
		if o.Distro == "" {
			o.Distro = linuxDistro(sys)
		}
		o.WSL = boolPtr(insideWSL(sys))
		o.Container = boolPtr(inContainer(sys))
	}
	return o
}

// linuxDistro reads PRETTY_NAME (or NAME) from /etc/os-release, falling back
// to /usr/lib/os-release.
func linuxDistro(sys System) string {
	for _, p := range []string{"/etc/os-release", "/usr/lib/os-release"} {
		if b, err := sys.ReadFile(p); err == nil {
			if name := parseOSRelease(string(b)); name != "" {
				return name
			}
		}
	}
	return ""
}

// parseOSRelease returns PRETTY_NAME, else NAME, from os-release text. Values
// may be double-quoted, single-quoted or bare.
func parseOSRelease(text string) string {
	var pretty, name string
	for _, line := range strings.Split(text, "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		}
		switch key {
		case "PRETTY_NAME":
			pretty = val
		case "NAME":
			name = val
		}
	}
	if pretty != "" {
		return clean(pretty, 64)
	}
	return clean(name, 64)
}

// insideWSL: WSL_DISTRO_NAME is set by WSL itself. Note WSLENV exists on a
// Windows host with WSL installed and proves nothing.
func insideWSL(sys System) bool {
	if sys.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	if b, err := sys.ReadFile("/proc/version"); err == nil {
		return strings.Contains(strings.ToLower(string(b)), "microsoft")
	}
	return false
}

func inContainer(sys System) bool {
	return sys.Exists("/.dockerenv") || sys.Exists("/run/.containerenv") ||
		sys.Getenv("container") != "" || sys.Getenv("KUBERNETES_SERVICE_HOST") != ""
}
