package env

import "fmt"

// Pure helpers shared by the platform code (kept untagged so every platform's
// tests run everywhere).

// windowsMachineName maps an IMAGE_FILE_MACHINE_* value to a Go architecture.
func windowsMachineName(m uint16) string {
	switch m {
	case 0x8664:
		return "amd64"
	case 0xAA64:
		return "arm64"
	case 0x014c:
		return "386"
	case 0x01c4:
		return "arm"
	}
	return ""
}

// unameMachineName maps `uname -m` output to a Go architecture.
func unameMachineName(m string) string {
	switch m {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	case "i386", "i486", "i586", "i686":
		return "386"
	case "armv6l", "armv7l", "arm":
		return "arm"
	}
	return ""
}

// windowsDistro names the Windows release from the version RtlGetVersion
// reports (Windows 11 still says major 10; builds from 22000 are Windows 11).
func windowsDistro(major, build uint32) string {
	switch {
	case major == 10 && build >= 22000:
		return "Windows 11"
	case major == 10:
		return "Windows 10"
	case major > 10:
		return "Windows"
	}
	return ""
}

func windowsVersionString(major, minor, build uint32) string {
	return fmt.Sprintf("%d.%d.%d", major, minor, build)
}
