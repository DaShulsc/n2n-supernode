package winutil

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi                = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedUdpTable = iphlpapi.NewProc("GetExtendedUdpTable")
)

const (
	afInet             = 2
	afInet6            = 23
	udpTableOwnerPID   = 1
	errorInsufficientB = 122
)

type mibUdpRowOwnerPID struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPID uint32
}

type mibUdp6RowOwnerPID struct {
	LocalAddr    [16]byte
	LocalScopeId uint32
	LocalPort    uint32
	OwningPID    uint32
}

// PortOwner describes a process bound to a UDP port.
type PortOwner struct {
	PID  uint32 `json:"pid"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// FindUDPPids returns all processes currently bound to the given UDP port on either IPv4 or IPv6.
func FindUDPPids(port int) ([]PortOwner, error) {
	seen := make(map[uint32]bool)
	var owners []PortOwner

	v4Err := collectUDPPids(afInet, port, seen, &owners)
	v6Err := collectUDPPids(afInet6, port, seen, &owners)
	if v4Err != nil && v6Err != nil {
		return nil, v4Err
	}
	return owners, nil
}

func collectUDPPids(family uint32, port int, seen map[uint32]bool, owners *[]PortOwner) error {
	var size uint32
	r, _, _ := procGetExtendedUdpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(family),
		udpTableOwnerPID,
		0,
	)
	if r != 0 && r != errorInsufficientB {
		return fmt.Errorf("GetExtendedUdpTable(%d) size failed: %d", family, r)
	}
	if size == 0 {
		return nil
	}
	buf := make([]byte, size+128)
	size = uint32(len(buf))
	r, _, _ = procGetExtendedUdpTable.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(family),
		udpTableOwnerPID,
		0,
	)
	if r != 0 {
		return fmt.Errorf("GetExtendedUdpTable(%d) failed: %d", family, r)
	}
	count := binary.LittleEndian.Uint32(buf[0:4])
	addOwner := func(rawPort, pid uint32) {
		p := int((rawPort&0xff)<<8 | (rawPort>>8)&0xff)
		if p == port && pid != 0 && !seen[pid] {
			seen[pid] = true
			path := QueryProcessPath(pid)
			name := filepath.Base(path)
			if path == "" {
				name = fmt.Sprintf("PID %d", pid)
			}
			*owners = append(*owners, PortOwner{
				PID:  pid,
				Name: name,
				Path: path,
			})
		}
	}
	if family == afInet6 {
		rowSize := unsafe.Sizeof(mibUdp6RowOwnerPID{})
		for i := uint32(0); i < count; i++ {
			off := 4 + uintptr(i)*rowSize
			if off+rowSize > uintptr(len(buf)) {
				break
			}
			row := (*mibUdp6RowOwnerPID)(unsafe.Pointer(&buf[off]))
			addOwner(row.LocalPort, row.OwningPID)
		}
		return nil
	}
	rowSize := unsafe.Sizeof(mibUdpRowOwnerPID{})
	for i := uint32(0); i < count; i++ {
		off := 4 + uintptr(i)*rowSize
		if off+rowSize > uintptr(len(buf)) {
			break
		}
		row := (*mibUdpRowOwnerPID)(unsafe.Pointer(&buf[off]))
		addOwner(row.LocalPort, row.OwningPID)
	}
	return nil
}

// FindProcessesByName returns PIDs of all running processes whose exe name matches (case-insensitive).
func FindProcessesByName(exeName string) ([]PortOwner, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, err
	}
	target := strings.ToLower(exeName)
	var res []PortOwner
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.ToLower(name) == target {
			res = append(res, PortOwner{
				PID:  pe.ProcessID,
				Name: name,
				Path: QueryProcessPath(pe.ProcessID),
			})
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return res, nil
}

// QueryProcessPath returns the full image path of a process, or "" if inaccessible.
func QueryProcessPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// KillPID forcefully terminates a process by PID.
func KillPID(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	_, _ = windows.WaitForSingleObject(h, 3000)
	return nil
}

// IsPathUnderDir reports whether procPath resides strictly inside baseDir (case-insensitive on Windows).
func IsPathUnderDir(procPath, baseDir string) bool {
	procPath = strings.TrimSpace(procPath)
	baseDir = strings.TrimSpace(baseDir)
	if procPath == "" || baseDir == "" {
		return false
	}
	absProc, err1 := filepath.Abs(procPath)
	absBase, err2 := filepath.Abs(baseDir)
	if err1 != nil || err2 != nil {
		return false
	}
	cleanProc := strings.ToLower(filepath.Clean(absProc))
	cleanBase := strings.ToLower(filepath.Clean(absBase))
	if !strings.HasSuffix(cleanBase, string(filepath.Separator)) {
		cleanBase += string(filepath.Separator)
	}
	return strings.HasPrefix(cleanProc, cleanBase)
}
