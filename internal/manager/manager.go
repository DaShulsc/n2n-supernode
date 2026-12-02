package manager

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"n2n-supernode/internal/config"
	"n2n-supernode/internal/logger"
	"n2n-supernode/internal/mgmt"
	"n2n-supernode/internal/winutil"
)

type State string

const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopping State = "stopping"
)

type Status struct {
	State          State  `json:"state"`
	Core           string `json:"core"` // "v3" | "n2n6"
	PID            int    `json:"pid"`
	StartedAt      int64  `json:"started_at"`
	UptimeSec      int64  `json:"uptime_sec"`
	UDPPort        int    `json:"udp_port"`
	Ports          []int  `json:"ports"`
	ManagementPort int    `json:"management_port"`
	SpoofEnabled   bool   `json:"spoof_enabled"`
	JobBound       bool   `json:"job_bound"`
	Version        string `json:"version"`
	LastError      string `json:"last_error"`
	SpoofHint      string `json:"spoof_hint"`
}

type EnvCheck struct {
	Core         string              `json:"core"`
	PortOK       bool                `json:"port_ok"`
	PortDetail   string              `json:"port_detail"`
	PortOwners   []winutil.PortOwner `json:"port_owners"`
	OrphanOK     bool                `json:"orphan_ok"`
	OrphanDetail string              `json:"orphan_detail"`
	JobBound     bool                `json:"job_bound"`
	FirewallOK   bool                `json:"firewall_ok"`
	FirewallMsg  string              `json:"firewall_msg"`
	BinaryOK     bool                `json:"binary_ok"`
	BinaryPath   string              `json:"binary_path"`
}

type instance struct {
	core            string
	cmd             *exec.Cmd
	pid             int
	done            chan struct{}
	waitErr         error
	mgmtCli         *mgmt.Client // used by v3
	mgmtPass        string
	startedAt       time.Time
	cfg             config.Config
	ports           []int
	intentionalStop atomic.Bool
}

// Manager controls both n2n v3 and lucktu/n2n6 supernode lifecycles with strict serialization,
// Job Object containment, orphan cleanup, port release verification, and safe live core switching.
type Manager struct {
	opMu    sync.Mutex // serializes Start / Stop / Restart / SwitchCore / Shutdown / ClearPortOccupiers
	stateMu sync.RWMutex

	baseDir  string
	binV3    string
	binN2N6  string
	verV3    string
	verN2N6  string
	store    *config.Store
	log      *logger.Logger
	job      *winutil.JobObject

	state        State
	cur          *instance
	lastError    string
	spoofHint    string
	shuttingDown bool
	restartGen   uint64

	crashTimes []time.Time
	onState    func(Status)
}

func New(baseDir string, store *config.Store, log *logger.Logger) *Manager {
	job, err := winutil.NewJobObject()
	if err != nil {
		log.Warnf("创建 Windows Job Object 失败: %v", err)
	}
	binV3 := filepath.Join(baseDir, "bin", "n2n-v3", "supernode.exe")
	if _, err := os.Stat(binV3); err != nil {
		// Backward-compatible fallback to bin/supernode.exe
		legacy := filepath.Join(baseDir, "bin", "supernode.exe")
		if _, err2 := os.Stat(legacy); err2 == nil {
			binV3 = legacy
		}
	}
	binN2N6 := filepath.Join(baseDir, "bin", "n2n6", "supernode.exe")

	m := &Manager{
		baseDir: baseDir,
		binV3:   binV3,
		binN2N6: binN2N6,
		store:   store,
		log:     log,
		job:     job,
		state:   StateStopped,
	}
	m.verV3 = probeVersion(binV3, "3.1.1")
	m.verN2N6 = probeVersion(binN2N6, "2.3_7.8")
	return m
}

func (m *Manager) SetStateHandler(fn func(Status)) {
	m.stateMu.Lock()
	m.onState = fn
	m.stateMu.Unlock()
}

func (m *Manager) BinaryPathFor(core string) string {
	if core == config.CoreN2N6 {
		return m.binN2N6
	}
	return m.binV3
}

func (m *Manager) BinaryPath() string {
	return m.BinaryPathFor(m.store.Get().ActiveCore)
}

func (m *Manager) VersionFor(core string) string {
	if core == config.CoreN2N6 {
		return m.verN2N6
	}
	return m.verV3
}

func probeVersion(binPath, fallback string) string {
	if _, err := os.Stat(binPath); err != nil {
		return "未找到"
	}
	cmd := exec.Command(binPath, "-h")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, _ := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "Welcome to n2n") {
			for _, p := range strings.Fields(line) {
				if strings.HasPrefix(p, "v.") || strings.HasPrefix(p, "v2") || strings.HasPrefix(p, "v3") {
					p = strings.TrimPrefix(p, "v.")
					return strings.TrimPrefix(p, "v")
				}
			}
		}
	}
	return fallback
}

func (m *Manager) Status() Status {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	cfg := m.store.Get()
	core := cfg.ActiveCore
	ports := cfg.ActivePorts()
	mainPort := ports[0]
	mgmtPort := cfg.ManagementPort
	if core == config.CoreN2N6 {
		mgmtPort = mgmt.N2N6DefaultMgmtPort
	}

	st := Status{
		State:          m.state,
		Core:           core,
		UDPPort:        mainPort,
		Ports:          ports,
		ManagementPort: mgmtPort,
		SpoofEnabled:   cfg.SpoofProtection,
		JobBound:       m.job != nil && m.state == StateRunning,
		Version:        m.VersionFor(core),
		LastError:      m.lastError,
		SpoofHint:      m.spoofHint,
	}
	if m.cur != nil {
		st.Core = m.cur.core
		st.PID = m.cur.pid
		st.StartedAt = m.cur.startedAt.Unix()
		st.Ports = m.cur.ports
		st.UDPPort = m.cur.ports[0]
		if m.cur.core == config.CoreN2N6 {
			st.ManagementPort = mgmt.N2N6DefaultMgmtPort
		} else {
			st.ManagementPort = m.cur.cfg.ManagementPort
		}
		st.SpoofEnabled = m.cur.cfg.SpoofProtection
		st.Version = m.VersionFor(m.cur.core)
		if m.state == StateRunning {
			st.UptimeSec = int64(time.Since(m.cur.startedAt).Seconds())
		}
	}
	return st
}

func (m *Manager) MgmtClient() *mgmt.Client {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if m.state != StateRunning || m.cur == nil || m.cur.core != config.CoreV3 {
		return nil
	}
	return m.cur.mgmtCli
}

func (m *Manager) RunningCore() string {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if m.state != StateRunning || m.cur == nil {
		return ""
	}
	return m.cur.core
}

func (m *Manager) CheckEnv() EnvCheck {
	cfg := m.store.Get()
	core := cfg.ActiveCore
	ports := cfg.ActivePorts()
	binPath := m.BinaryPathFor(core)

	m.stateMu.RLock()
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	running := m.state == StateRunning
	m.stateMu.RUnlock()

	ec := EnvCheck{
		Core:       core,
		BinaryPath: binPath,
		JobBound:   m.job != nil && running,
	}
	if _, err := os.Stat(binPath); err == nil {
		ec.BinaryOK = true
	}

	// Check all required UDP ports (v3: [port, mgmtPort], n2n6: [port, port+1, 5646])
	mgmtPort := cfg.ManagementPort
	if core == config.CoreN2N6 {
		mgmtPort = mgmt.N2N6DefaultMgmtPort
	}
	checkPorts := append([]int{}, ports...)
	checkPorts = append(checkPorts, mgmtPort)

	var conflicts []string
	var allOthers []winutil.PortOwner
	for _, p := range checkPorts {
		owners, err := winutil.FindUDPPids(p)
		if err != nil {
			continue
		}
		for _, o := range owners {
			if o.PID != myPID {
				allOthers = append(allOthers, o)
				conflicts = append(conflicts, fmt.Sprintf("%d:%s(%d)", p, o.Name, o.PID))
			}
		}
	}
	ec.PortOwners = allOthers
	if len(allOthers) == 0 {
		ec.PortOK = true
		if len(ports) == 2 {
			if running {
				ec.PortDetail = fmt.Sprintf("UDP %d & %d 正常独占监听", ports[0], ports[1])
			} else {
				ec.PortDetail = fmt.Sprintf("UDP %d & %d 空闲可用（含 NAT 探测）", ports[0], ports[1])
			}
		} else {
			if running {
				ec.PortDetail = fmt.Sprintf("UDP %d 正常独占监听", ports[0])
			} else {
				ec.PortDetail = fmt.Sprintf("UDP %d 空闲可用", ports[0])
			}
		}
	} else {
		ec.PortOK = false
		ec.PortDetail = "被占用: " + strings.Join(conflicts, ", ")
	}

	// Check orphan supernode.exe processes belonging to this application directory
	procs, _ := winutil.FindProcessesByName("supernode.exe")
	var orphans []winutil.PortOwner
	for _, p := range procs {
		if p.PID != myPID && winutil.IsPathUnderDir(p.Path, m.baseDir) {
			orphans = append(orphans, p)
		}
	}
	if len(orphans) == 0 {
		ec.OrphanOK = true
		ec.OrphanDetail = "无残留 supernode 进程"
	} else {
		ec.OrphanOK = false
		ec.OrphanDetail = fmt.Sprintf("发现 %d 个残留 supernode.exe", len(orphans))
	}

	fw := winutil.CheckFirewall(core, ports, binPath)
	ec.FirewallOK = fw.Allowed
	ec.FirewallMsg = fw.Detail
	return ec
}

func (m *Manager) emitState() {
	st := m.Status()
	m.stateMu.RLock()
	fn := m.onState
	m.stateMu.RUnlock()
	if fn != nil {
		fn(st)
	}
}

func (m *Manager) setState(s State, lastErr string) {
	m.stateMu.Lock()
	m.state = s
	if lastErr != "" || s == StateRunning || s == StateStarting {
		m.lastError = lastErr
	}
	if s == StateStarting {
		m.spoofHint = ""
	}
	m.stateMu.Unlock()
	m.emitState()
}

func randomPassword() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// CleanupOrphans terminates any legacy supernode-web.exe watchdog and stray supernode.exe processes
// belonging to this application directory that are not owned by this Manager.
func (m *Manager) CleanupOrphans() int {
	m.stateMu.RLock()
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	m.stateMu.RUnlock()

	killed := 0
	if legacyWatchdogs, err := winutil.FindProcessesByName("supernode-web.exe"); err == nil {
		for _, w := range legacyWatchdogs {
			if !winutil.IsPathUnderDir(w.Path, m.baseDir) {
				continue
			}
			m.log.Warnf("检测到旧版 supernode-web.exe 守护进程 (PID %d)，正在停止以防端口被抢占...", w.PID)
			if err := winutil.KillPID(w.PID); err == nil {
				killed++
			}
		}
	}

	procs, err := winutil.FindProcessesByName("supernode.exe")
	if err != nil {
		return killed
	}
	for _, p := range procs {
		if p.PID == myPID || !winutil.IsPathUnderDir(p.Path, m.baseDir) {
			continue
		}
		m.log.Warnf("检测到本程序残留 supernode.exe (PID %d, %s)，正在清理...", p.PID, p.Path)
		if err := winutil.KillPID(p.PID); err == nil {
			killed++
			m.log.Infof("已清理残留进程 PID %d", p.PID)
		} else {
			m.log.Errorf("清理残留进程 PID %d 失败: %v", p.PID, err)
		}
	}
	return killed
}

// ClearPortOccupiers forcefully terminates any external processes occupying the required UDP ports
// (both the main service UDP port(s) and the management UDP port), plus any legacy watchdogs or orphans,
// and waits until all required UDP ports are completely free (excluding this Manager's active PID).
func (m *Manager) ClearPortOccupiers() (int, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stateMu.Lock()
	m.restartGen++
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	m.stateMu.Unlock()

	selfPID := uint32(os.Getpid())
	cfg := m.store.Get()
	ports := append([]int{}, cfg.ActivePorts()...)
	if cfg.ActiveCore == config.CoreN2N6 {
		ports = append(ports, mgmt.N2N6DefaultMgmtPort)
	} else {
		ports = append(ports, cfg.ManagementPort)
	}

	killed := m.CleanupOrphans()
	seenPID := make(map[uint32]bool)

	for _, p := range ports {
		owners, err := winutil.FindUDPPids(p)
		if err != nil {
			continue
		}
		for _, o := range owners {
			if o.PID == 0 || o.PID == myPID || o.PID == selfPID || seenPID[o.PID] {
				continue
			}
			// Protect companion N2N Edge Pro GUI if running on the same machine
			if strings.EqualFold(o.Name, "N2N边缘节点.exe") {
				continue
			}
			seenPID[o.PID] = true
			m.log.Warnf("正在强制清除占用 UDP 端口 %d 的进程: %s (PID %d)...", p, o.Name, o.PID)
			if err := winutil.KillPID(o.PID); err == nil {
				killed++
				m.log.Infof("已终止占用端口 %d 的进程 %s (PID %d)", p, o.Name, o.PID)
			} else {
				// Fallback to elevated taskkill if standard OpenProcess termination failed
				_ = winutil.RunElevatedCmd(fmt.Sprintf("/C taskkill /F /PID %d /T >nul 2>&1", o.PID))
				killed++
			}
		}
	}

	if !m.waitPortsFreeExcluding(ports, myPID, 2000*time.Millisecond) {
		msg := "部分端口仍被系统进程占用，请尝试在设置中更换其他 UDP 端口"
		m.stateMu.Lock()
		m.lastError = msg
		m.stateMu.Unlock()
		m.emitState()
		return killed, errors.New(msg)
	}

	m.stateMu.Lock()
	if strings.Contains(m.lastError, "占用") || strings.Contains(strings.ToLower(m.lastError), "bind") {
		m.lastError = ""
	}
	m.stateMu.Unlock()
	m.emitState()

	return killed, nil
}

// waitPortsFree polls until all given UDP ports have zero bound processes (up to timeout).
func (m *Manager) waitPortsFree(ports []int, timeout time.Duration) bool {
	return m.waitPortsFreeExcluding(ports, 0, timeout)
}

func (m *Manager) waitPortsFreeExcluding(ports []int, excludePID uint32, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		busy := false
		for _, p := range ports {
			if owners, err := winutil.FindUDPPids(p); err == nil {
				for _, o := range owners {
					if o.PID != 0 && o.PID != excludePID {
						busy = true
						break
					}
				}
			}
			if busy {
				break
			}
		}
		if !busy {
			return true
		}
		time.Sleep(80 * time.Millisecond)
	}
	return false
}

func (m *Manager) Start() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stateMu.Lock()
	m.restartGen++
	m.stateMu.Unlock()
	return m.startLocked()
}

func (m *Manager) startLocked() error {
	m.stateMu.RLock()
	curState := m.state
	shutting := m.shuttingDown
	m.stateMu.RUnlock()
	if shutting {
		return errors.New("程序正在退出")
	}
	if curState != StateStopped {
		return fmt.Errorf("当前状态为 %s，无法启动", curState)
	}

	cfg := m.store.Get()
	core := cfg.ActiveCore
	binPath := m.BinaryPathFor(core)
	ports := cfg.ActivePorts()

	if _, err := os.Stat(binPath); err != nil {
		msg := fmt.Sprintf("未找到 %s 核心文件 (%s)", core, binPath)
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return errors.New(msg)
	}

	m.setState(StateStarting, "")

	// 1. Clean up any orphan supernode.exe processes first (prevents SO_REUSEADDR dual-bind!)
	mgmtPort := cfg.ManagementPort
	if core == config.CoreN2N6 {
		mgmtPort = mgmt.N2N6DefaultMgmtPort
	}
	allRequiredPorts := append([]int{}, ports...)
	allRequiredPorts = append(allRequiredPorts, mgmtPort)

	if n := m.CleanupOrphans(); n > 0 {
		m.waitPortsFree(allRequiredPorts, 1500*time.Millisecond)
	}

	// 2. Check all required UDP ports (including management port) are completely free
	for _, p := range allRequiredPorts {
		if owners, err := winutil.FindUDPPids(p); err == nil && len(owners) > 0 {
			names := make([]string, 0, len(owners))
			for _, o := range owners {
				names = append(names, fmt.Sprintf("%s (PID %d)", o.Name, o.PID))
			}
			msg := fmt.Sprintf("UDP 端口 %d 已被占用: %s", p, strings.Join(names, ", "))
			m.log.Error(msg)
			m.setState(StateStopped, msg)
			return errors.New(msg)
		}
	}

	// 3. Build core-specific CLI arguments
	var args []string
	var mgmtPass string
	if core == config.CoreN2N6 {
		args = []string{"-l", fmt.Sprintf("%d", cfg.N2N6.UDPPort)}
		switch cfg.N2N6.IPMode {
		case "4":
			args = append(args, "-4")
		case "6":
			args = append(args, "-6")
		}
		if tok := strings.TrimSpace(cfg.N2N6.PeerToken); tok != "" {
			args = append(args, "-E", tok)
		}
		if !cfg.N2N6.RelayAdvert {
			args = append(args, "-Z", "0")
		}
		if cfg.N2N6.StatsLimit {
			statsPath := filepath.Join(m.baseDir, "n2n6_stats.dat")
			args = append(args, "-c", statsPath)
		}
		if bAddr := strings.TrimSpace(cfg.N2N6.BrotherAddr); bAddr != "" {
			args = append(args, "-b", bAddr)
		}
		if bTok := strings.TrimSpace(cfg.N2N6.BrotherToken); bTok != "" {
			args = append(args, "-B", bTok)
		}
		if cfg.Verbose {
			args = append(args, "-v")
		}
	} else {
		mgmtPass = randomPassword()
		args = []string{
			"-p", fmt.Sprintf("%d", cfg.UDPPort),
			"-t", fmt.Sprintf("%d", cfg.ManagementPort),
			"--management-password", mgmtPass,
		}
		if strings.TrimSpace(cfg.Federation) != "" {
			args = append(args, "-F", strings.TrimSpace(cfg.Federation))
		}
		if strings.TrimSpace(cfg.AutoIPRange) != "" {
			args = append(args, "-a", strings.TrimSpace(cfg.AutoIPRange))
		}
		if !cfg.SpoofProtection {
			args = append(args, "-M")
		}
		if cfg.Verbose {
			args = append(args, "-v")
		}
	}

	// Log sanitized args (mask tokens & passwords)
	safeArgs := make([]string, len(args))
	copy(safeArgs, args)
	for i := range safeArgs {
		if (safeArgs[i] == "--management-password" || safeArgs[i] == "-E" || safeArgs[i] == "-B") && i+1 < len(safeArgs) {
			safeArgs[i+1] = "******"
		}
	}
	m.log.Infof("正在启动 [%s] supernode.exe，参数: %s", core, strings.Join(safeArgs, " "))

	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(binPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windowsCreateNoWindow,
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.setState(StateStopped, err.Error())
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.setState(StateStopped, err.Error())
		return err
	}

	if err := cmd.Start(); err != nil {
		msg := fmt.Sprintf("启动 [%s] supernode.exe 失败: %v", core, err)
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return errors.New(msg)
	}

	pid := cmd.Process.Pid
	if m.job != nil {
		if err := m.job.AssignPID(pid); err != nil {
			m.log.Warnf("绑定 Job Object 失败 (PID %d): %v", pid, err)
		}
	}

	inst := &instance{
		core:      core,
		cmd:       cmd,
		pid:       pid,
		done:      make(chan struct{}),
		mgmtPass:  mgmtPass,
		startedAt: time.Now(),
		cfg:       cfg,
		ports:     ports,
	}
	if core == config.CoreV3 {
		inst.mgmtCli = mgmt.NewClient(cfg.ManagementPort, mgmtPass)
	}

	m.stateMu.Lock()
	m.cur = inst
	m.stateMu.Unlock()

	go m.pipeReader(stdout)
	go m.pipeReader(stderr)
	go m.waitProcess(inst)

	// Wait until management port responds (confirms core is alive & ready)
	deadline := time.Now().Add(2500 * time.Millisecond)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-inst.done:
			msg := fmt.Sprintf("[%s] supernode.exe 启动后立即退出: %v", core, inst.waitErr)
			m.log.Error(msg)
			m.stateMu.Lock()
			if m.cur == inst {
				m.cur = nil
			}
			m.stateMu.Unlock()
			m.setState(StateStopped, msg)
			return errors.New(msg)
		default:
		}
		if core == config.CoreN2N6 {
			if _, err := mgmt.QueryN2N6(mgmt.N2N6DefaultMgmtPort); err == nil {
				ready = true
				break
			}
		} else if inst.mgmtCli != nil {
			if _, err := inst.mgmtCli.QueryTimestamps(); err == nil {
				ready = true
				break
			}
		}
		time.Sleep(140 * time.Millisecond)
	}

	if !ready {
		m.log.Warnf("[%s] supernode.exe (PID %d) 已启动，管理端口暂未响应", core, pid)
	} else {
		m.log.Infof("[%s] supernode.exe 已就绪 (PID %d, UDP %v)", core, pid, ports)
	}
	m.setState(StateRunning, "")
	return nil
}

const windowsCreateNoWindow = 0x08000000

func (m *Manager) pipeReader(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lvl := logger.LevelInfo
		low := strings.ToLower(line)
		switch {
		case strings.Contains(low, "error:") || strings.Contains(low, "fatal"):
			lvl = logger.LevelError
		case strings.Contains(low, "warning:"):
			lvl = logger.LevelWarn
		}
		m.log.LogRaw(lvl, line)

		if strings.Contains(low, "already in use") || strings.Contains(low, "spoofing") {
			m.stateMu.Lock()
			m.spoofHint = "检测到客户端 MAC/IP 冲突被拒绝，等待 1~2 分钟自动恢复，或可在设置中关闭“MAC/IP 防冒用保护”以允许立即重连"
			m.stateMu.Unlock()
			m.emitState()
		}
	}
}

func (m *Manager) waitProcess(inst *instance) {
	inst.waitErr = inst.cmd.Wait()
	close(inst.done)

	m.stateMu.Lock()
	isCur := m.cur == inst
	intentional := inst.intentionalStop.Load()
	shutting := m.shuttingDown
	gen := m.restartGen
	if isCur {
		m.cur = nil
	}
	m.stateMu.Unlock()

	if !isCur || intentional || shutting {
		return
	}

	m.log.Errorf("[%s] supernode.exe (PID %d) 意外退出: %v", inst.core, inst.pid, inst.waitErr)
	m.setState(StateStopped, fmt.Sprintf("进程意外退出: %v", inst.waitErr))

	cfg := m.store.Get()
	if !cfg.AutoRestart {
		return
	}

	now := time.Now()
	m.stateMu.Lock()
	var recent []time.Time
	for _, t := range m.crashTimes {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	recent = append(recent, now)
	m.crashTimes = recent
	crashCount := len(recent)
	m.stateMu.Unlock()

	if crashCount > 3 {
		msg := "1 分钟内崩溃超过 3 次，已停止自动重启"
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return
	}

	m.log.Warnf("2 秒后自动重启 [%s] supernode.exe (第 %d/3 次)...", inst.core, crashCount)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m.stateMu.RLock()
		aborted := m.shuttingDown || m.restartGen != gen
		m.stateMu.RUnlock()
		if aborted {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stateMu.RLock()
	aborted := m.shuttingDown || m.restartGen != gen || m.state != StateStopped
	m.stateMu.RUnlock()
	if aborted {
		return
	}
	_ = m.startLocked()
}

func (m *Manager) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stateMu.Lock()
	m.restartGen++
	m.stateMu.Unlock()
	return m.stopLocked()
}

func (m *Manager) stopLocked() error {
	m.stateMu.RLock()
	inst := m.cur
	curState := m.state
	m.stateMu.RUnlock()

	if curState == StateStopped || inst == nil {
		return nil
	}

	inst.intentionalStop.Store(true)
	m.setState(StateStopping, "")
	m.log.Infof("正在停止 [%s] supernode.exe (PID %d)...", inst.core, inst.pid)

	if inst.core == config.CoreV3 && inst.mgmtCli != nil {
		// v3 supports graceful UDP stop command
		if err := inst.mgmtCli.Stop(); err != nil {
			m.log.Debugf("管理端口优雅停止请求失败: %v", err)
		}
		select {
		case <-inst.done:
			m.log.Infof("[v3] supernode.exe (PID %d) 已正常退出", inst.pid)
		case <-time.After(5 * time.Second):
			m.log.Warnf("[v3] supernode.exe (PID %d) 5 秒内未退出，强制终止该 PID", inst.pid)
			_ = winutil.KillPID(uint32(inst.pid))
			select {
			case <-inst.done:
			case <-time.After(3 * time.Second):
			}
		}
	} else {
		// n2n6 does not have a UDP stop command on Windows; terminate exact PID and wait for full exit
		_ = winutil.KillPID(uint32(inst.pid))
		select {
		case <-inst.done:
			m.log.Infof("[n2n6] supernode.exe (PID %d) 已完全退出", inst.pid)
		case <-time.After(3 * time.Second):
			m.log.Warnf("[n2n6] 等待 PID %d 退出超时", inst.pid)
		}
	}

	// Verify old UDP ports are completely released by the OS before returning
	if !m.waitPortsFree(inst.ports, 2500*time.Millisecond) {
		m.log.Warnf("端口 %v 释放较慢，再次检查残留进程", inst.ports)
		m.CleanupOrphans()
		m.waitPortsFree(inst.ports, 1500*time.Millisecond)
	}

	m.stateMu.Lock()
	if m.cur == inst {
		m.cur = nil
	}
	m.stateMu.Unlock()
	m.setState(StateStopped, "")
	return nil
}

func (m *Manager) Restart() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stateMu.Lock()
	m.restartGen++
	m.stateMu.Unlock()
	if err := m.stopLocked(); err != nil {
		return err
	}
	time.Sleep(120 * time.Millisecond)
	return m.startLocked()
}

// SwitchCore strictly serializes switching between v3 and n2n6.
// If the current core is running, it guarantees the old process has completely exited
// and all UDP ports are released before starting the new core.
func (m *Manager) SwitchCore(targetCore string, onStep func(step int)) (wasRunning bool, err error) {
	if targetCore != config.CoreV3 && targetCore != config.CoreN2N6 {
		return false, fmt.Errorf("不支持的内核: %s", targetCore)
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stateMu.Lock()
	m.restartGen++
	wasRunning = m.state == StateRunning || m.state == StateStarting
	oldInst := m.cur
	m.lastError = ""
	m.spoofHint = ""
	m.stateMu.Unlock()

	curCore := m.store.Get().ActiveCore
	if curCore == targetCore && !wasRunning {
		return false, nil
	}

	m.log.Infof("开始切换内核: %s → %s (当前运行中: %v)", curCore, targetCore, wasRunning)

	if wasRunning {
		if onStep != nil {
			onStep(0) // Step 0: stopping old core
		}
		if err := m.stopLocked(); err != nil {
			return true, err
		}
		if onStep != nil {
			onStep(1) // Step 1: verifying exit & port release
		}
		m.CleanupOrphans()
		if oldInst != nil {
			m.waitPortsFree(oldInst.ports, 2000*time.Millisecond)
		}
	}

	// Persist active core selection
	if _, err := m.store.SetActiveCore(targetCore); err != nil {
		return wasRunning, err
	}
	m.emitState()

	if wasRunning {
		if onStep != nil {
			onStep(2) // Step 2: starting new core
		}
		if err := m.startLocked(); err != nil {
			return true, err
		}
		if onStep != nil {
			onStep(3) // Step 3: done
		}
	}

	m.log.Infof("内核切换完成: 当前激活 [%s]", targetCore)
	return wasRunning, nil
}

func (m *Manager) Shutdown(onStep func(step int)) {
	m.stateMu.Lock()
	m.shuttingDown = true
	m.restartGen++
	m.stateMu.Unlock()

	if onStep != nil {
		onStep(0)
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	_ = m.stopLocked()
	if onStep != nil {
		onStep(1)
	}

	if m.job != nil {
		_ = m.job.Close()
		m.job = nil
	}
	m.CleanupOrphans()
	if onStep != nil {
		onStep(2)
	}
}
