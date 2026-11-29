//go:build windows

package env

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
)

// Native uses Windows APIs through the standard library only; no program is started.
func (Host) Native() Native {
	n := Native{ParentProcess: parentProcessName(), CodePage: consoleOutputCP()}
	if major, minor, build, workstation, ok := realWindowsVersion(); ok {
		n.OSVersion = windowsVersionString(major, minor, build)
		n.Distro = windowsDistro(major, build, workstation)
	}
	n.Machine = nativeMachine()
	if e, ok := processElevated(); ok {
		n.Elevated = boolPtr(e)
	}
	return n
}

// osVersionInfoEx is OSVERSIONINFOEXW.
type osVersionInfoEx struct {
	size         uint32
	major, minor uint32
	build        uint32
	platform     uint32
	csd          [128]uint16
	spMajor      uint16
	spMinor      uint16
	suite        uint16
	productType  byte
	reserved     byte
}

// realWindowsVersion uses RtlGetVersion: GetVersion lies without a manifest.
func realWindowsVersion() (major, minor, build uint32, workstation, ok bool) {
	proc := ntdll.NewProc("RtlGetVersion")
	if proc.Find() != nil {
		return 0, 0, 0, false, false
	}
	var v osVersionInfoEx
	v.size = uint32(unsafe.Sizeof(v))
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&v))); r != 0 {
		return 0, 0, 0, false, false
	}
	const verNTWorkstation = 1 // VER_NT_WORKSTATION; 2 and 3 are servers
	return v.major, v.minor, v.build, v.productType == verNTWorkstation, true
}

// nativeMachine uses IsWow64Process2 (Windows 10 1709 and later), which reports
// the real machine even for an emulated x64 process on ARM64. On older systems
// an x64 process cannot be emulated on ARM64, so the build architecture holds.
func nativeMachine() string {
	proc := kernel32.NewProc("IsWow64Process2")
	if proc.Find() != nil {
		return ""
	}
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return ""
	}
	var processMachine, native uint16
	r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&processMachine)), uintptr(unsafe.Pointer(&native)))
	if r == 0 {
		return ""
	}
	return windowsMachineName(native)
}

func consoleOutputCP() uint32 {
	proc := kernel32.NewProc("GetConsoleOutputCP")
	if proc.Find() != nil {
		return 0
	}
	r, _, _ := proc.Call()
	return uint32(r)
}

// tokenElevation is the TokenElevation information class.
const tokenElevation = 20

func processElevated() (elevated, ok bool) {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return false, false
	}
	var tok syscall.Token
	if err := syscall.OpenProcessToken(h, syscall.TOKEN_QUERY, &tok); err != nil {
		return false, false
	}
	defer tok.Close()
	var elev, n uint32
	if err := syscall.GetTokenInformation(tok, tokenElevation, (*byte)(unsafe.Pointer(&elev)), uint32(unsafe.Sizeof(elev)), &n); err != nil {
		return false, false
	}
	return elev != 0, true
}

// parentProcessName finds the parent's executable file name in a process
// snapshot. A parent that already exited whose id was reused can give a wrong
// name; the value is informational only.
func parentProcessName() string {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := syscall.Process32First(snap, &pe); err != nil {
		return ""
	}
	self := uint32(os.Getpid())
	var ppid uint32
	names := make(map[uint32]string)
	for {
		names[pe.ProcessID] = syscall.UTF16ToString(pe.ExeFile[:])
		if pe.ProcessID == self {
			ppid = pe.ParentProcessID
		}
		if err := syscall.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	if ppid == 0 {
		return ""
	}
	return names[ppid]
}
