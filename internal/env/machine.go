package env

import "fmt"

// Pure helpers shared by the platform code (kept untagged so every platform's
// tests run everywhere).

// emulated reports whether a build for binary runs through emulation or
// translation on machine. A 32-bit build on its 64-bit sibling (386 on amd64,
// arm on arm64) is native compatibility mode, not emulation.
func emulated(binary, machine string) bool {
	switch {
	case binary == machine:
		return false
	case binary == "386" && machine == "amd64", binary == "arm" && machine == "arm64":
		return false
	}
	return true
}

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

// windowsDistro names the Windows release from what RtlGetVersion reports.
// The build number alone is not enough: Windows 11 24H2 and Windows Server 2025
// share build 26100, so the product type (workstation or server) decides.
// Windows 11 still reports major 10; workstation builds from 22000 are Windows 11.
func windowsDistro(major, build uint32, workstation bool) string {
	if !workstation {
		switch {
		case build >= 26100:
			return "Windows Server 2025"
		case build >= 20348:
			return "Windows Server 2022"
		case build >= 17763:
			return "Windows Server 2019"
		case build >= 14393:
			return "Windows Server 2016"
		}
		return "Windows Server"
	}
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
