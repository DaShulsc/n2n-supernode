package winutil

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)

const seeMaskNoCloseProcess = 0x00000040

type shellExecuteInfoW struct {
	CbSize         uint32
	FMask          uint32
	Hwnd           windows.Handle
	LpVerb         *uint16
	LpFile         *uint16
	LpParameters   *uint16
	LpDirectory    *uint16
	NShow          int32
	HInstApp       windows.Handle
	LpIDList       uintptr
	LpClass        *uint16
	HKeyClass      windows.Handle
	DwHotKey       uint32
	HIconOrMonitor windows.Handle
	HProcess       windows.Handle
}

type FirewallStatus struct {
	Allowed bool   `json:"allowed"`
	Detail  string `json:"detail"`
}

func ruleNameForCore(core string) string {
	if core == "n2n6" {
		return "N2N6 Supernode UDP"
	}
	return "N2N Supernode UDP"
}

func tcpRuleNameForCore(core string) string {
	if core == "n2n6" {
		return "N2N6 Supernode TCP"
	}
	return "N2N Supernode TCP"
}

func joinPorts(ports []int) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, ",")
}

// IsAdmin checks if the current process already has Administrator privileges.
func IsAdmin() bool {
	var sid *windows.SID
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY,
		2,
		windows.SECURITY_BUILTIN_DOMAIN_RID,
		windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0,
		&sid,
	)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)
	member, err := windows.Token(0).IsMember(sid)
	return err == nil && member
}

// RunSilentCmd executes a cmd.exe script silently without elevation prompt.
func RunSilentCmd(script string) error {
	cmd := exec.Command("cmd.exe", "/C", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func textContainsExactPort(text string, port int) bool {
	pat := fmt.Sprintf(`(^|[^0-9])%d([^0-9]|$)`, port)
	matched, _ := regexp.MatchString(pat, text)
	return matched
}

func checkSingleFirewallRule(ruleName string, ports []int, supernodePath string) (exists bool, portsOK bool, progOK bool) {
	cmdLine := fmt.Sprintf(`chcp 65001>nul & netsh advfirewall firewall show rule name="%s" verbose`, ruleName)
	cmd := exec.Command("cmd.exe", "/C", cmdLine)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, false, false
	}
	text := string(out)
	portsOK = true
	for _, p := range ports {
		if !textContainsExactPort(text, p) {
			portsOK = false
			break
		}
	}
	progOK = supernodePath == "" || strings.Contains(strings.ToLower(text), strings.ToLower(supernodePath))
	return true, portsOK, progOK
}

// CheckFirewall checks whether BOTH UDP and TCP inbound allow rules exist for the given ports and supernode path.
// Uses chcp 65001 so netsh outputs UTF-8 even when supernodePath contains Chinese characters.
func CheckFirewall(core string, ports []int, supernodePath string) FirewallStatus {
	udpRule := ruleNameForCore(core)
	tcpRule := tcpRuleNameForCore(core)
	portLabel := joinPorts(ports)

	udpExists, udpPortsOK, udpProgOK := checkSingleFirewallRule(udpRule, ports, supernodePath)
	if !udpExists {
		return FirewallStatus{
			Allowed: false,
			Detail:  fmt.Sprintf("未检测到放行规则 (UDP/TCP %s)", portLabel),
		}
	}
	if !udpProgOK {
		return FirewallStatus{
			Allowed: false,
			Detail:  "检测到旧路径规则，请重新一键放行",
		}
	}
	if !udpPortsOK {
		return FirewallStatus{
			Allowed: false,
			Detail:  fmt.Sprintf("规则端口与当前 %s 不一致，请更新放行", portLabel),
		}
	}

	tcpExists, tcpPortsOK, tcpProgOK := checkSingleFirewallRule(tcpRule, ports, supernodePath)
	if !tcpExists || !tcpPortsOK || !tcpProgOK {
		return FirewallStatus{
			Allowed: false,
			Detail:  fmt.Sprintf("缺少 TCP 放行规则 (%s)，请点击一键放行补全", portLabel),
		}
	}

	return FirewallStatus{
		Allowed: true,
		Detail:  fmt.Sprintf("已放行 UDP/TCP %s", portLabel),
	}
}

// AllowFirewallElevated adds inbound allow rules for both UDP and TCP on the configured ports
// so n2n6 WebSocket relay (-w) and v3 TCP mode also pass through.
// Runs directly when already elevated, or via a single UAC prompt otherwise.
func AllowFirewallElevated(core string, ports []int, supernodePath string) error {
	ruleName := ruleNameForCore(core)
	tcpRuleName := tcpRuleNameForCore(core)
	portList := joinPorts(ports)
	script := fmt.Sprintf(
		`/C chcp 65001>nul & netsh advfirewall firewall delete rule name="%s" >nul 2>&1 & netsh advfirewall firewall delete rule name="%s" >nul 2>&1 & netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=UDP localport=%s program="%s" enable=yes profile=any & netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=TCP localport=%s program="%s" enable=yes profile=any >nul 2>&1`,
		ruleName, tcpRuleName, ruleName, portList, supernodePath, tcpRuleName, portList, supernodePath,
	)
	if IsAdmin() {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(script), "/C"))
		return RunSilentCmd(trimmed)
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("cmd.exe")
	params, _ := syscall.UTF16PtrFromString(script)

	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verb,
		LpFile:       file,
		LpParameters: params,
		NShow:        0, // SW_HIDE
	}

	r, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if err == windows.ERROR_CANCELLED {
			return fmt.Errorf("用户取消了管理员授权")
		}
		return fmt.Errorf("请求管理员权限失败: %v", err)
	}
	if sei.HProcess != 0 {
		defer windows.CloseHandle(sei.HProcess)
		_, _ = windows.WaitForSingleObject(sei.HProcess, 30000)
	}
	return nil
}

// RunElevatedCmd executes a cmd.exe script directly if already elevated, or via UAC ShellExecuteExW("runas").
func RunElevatedCmd(script string) error {
	if IsAdmin() {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(script), "/C"))
		return RunSilentCmd(trimmed)
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("cmd.exe")
	params, _ := syscall.UTF16PtrFromString(script)

	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verb,
		LpFile:       file,
		LpParameters: params,
		NShow:        0,
	}
	r, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		return err
	}
	if sei.HProcess != 0 {
		defer windows.CloseHandle(sei.HProcess)
		_, _ = windows.WaitForSingleObject(sei.HProcess, 15000)
	}
	return nil
}

// OpenFolder opens a directory in Windows Explorer.
func OpenFolder(dir string) error {
	cmd := exec.Command("explorer", dir)
	return cmd.Start()
}
