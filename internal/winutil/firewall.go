package winutil

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const firewallRuleName = "N2N Supernode UDP"

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32.NewProc("ShellExecuteW")
)

type FirewallStatus struct {
	Allowed bool   `json:"allowed"`
	Detail  string `json:"detail"`
}

// CheckFirewall checks whether an inbound allow rule exists for the given UDP port and supernode path.
func CheckFirewall(port int, supernodePath string) FirewallStatus {
	cmd := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+firewallRuleName, "verbose")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return FirewallStatus{
			Allowed: false,
			Detail:  fmt.Sprintf("未检测到放行规则 (UDP %d)", port),
		}
	}
	text := string(out)
	portStr := fmt.Sprintf("%d", port)
	hasPort := strings.Contains(text, portStr)
	hasProg := supernodePath == "" || strings.Contains(strings.ToLower(text), strings.ToLower(supernodePath))
	if hasPort && hasProg {
		return FirewallStatus{
			Allowed: true,
			Detail:  fmt.Sprintf("已放行 UDP %d", port),
		}
	}
	if !hasProg {
		return FirewallStatus{
			Allowed: false,
			Detail:  "检测到旧路径规则，请重新一键放行",
		}
	}
	return FirewallStatus{
		Allowed: false,
		Detail:  fmt.Sprintf("规则端口与当前 %d 不一致，请更新放行", port),
	}
}

// AllowFirewallElevated triggers a single UAC prompt to add/update the Windows Firewall inbound rule
// for the specified UDP port and supernode.exe path.
func AllowFirewallElevated(port int, supernodePath string) error {
	// Delete old rule (if any) and add fresh inbound allow rule in a single elevated cmd.exe call.
	script := fmt.Sprintf(
		`/C netsh advfirewall firewall delete rule name="%s" >nul 2>&1 & netsh advfirewall firewall add rule name="%s" dir=in action=allow protocol=UDP localport=%d program="%s" enable=yes profile=any`,
		firewallRuleName, firewallRuleName, port, supernodePath,
	)
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("cmd.exe")
	params, _ := syscall.UTF16PtrFromString(script)
	r, _, err := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		0,
		0, // SW_HIDE
	)
	if r <= 32 {
		if r == 5 || err == windows.ERROR_CANCELLED {
			return fmt.Errorf("用户取消了管理员授权")
		}
		return fmt.Errorf("请求管理员权限失败 (code %d)", r)
	}
	return nil
}

// OpenFolder opens a directory in Windows Explorer.
func OpenFolder(dir string) error {
	cmd := exec.Command("explorer", dir)
	return cmd.Start()
}
