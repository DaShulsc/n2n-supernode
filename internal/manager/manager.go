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
	PID            int    `json:"pid"`
	StartedAt      int64  `json:"started_at"`
	UptimeSec      int64  `json:"uptime_sec"`
	UDPPort        int    `json:"udp_port"`
	ManagementPort int    `json:"management_port"`
	SpoofEnabled   bool   `json:"spoof_enabled"`
	JobBound       bool   `json:"job_bound"`
	Version        string `json:"version"`
	LastError      string `json:"last_error"`
	SpoofHint      string `json:"spoof_hint"`
}

type EnvCheck struct {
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
	cmd       *exec.Cmd
	pid       int
	done      chan struct{}
	waitErr   error
	mgmtCli   *mgmt.Client
	mgmtPass  string
	startedAt time.Time
	cfg       config.Config
	intentionalStop bool
}

// Manager controls the supernode.exe lifecycle with strict serialization,
// Job Object containment, orphan cleanup, and crash auto-restart.
type Manager struct {
	opMu    sync.Mutex // serializes Start / Stop / Restart / Shutdown
	stateMu sync.RWMutex

	binPath string
	version string
	store   *config.Store
	log     *logger.Logger
	job     *winutil.JobObject

	state     State
	cur       *instance
	lastError string
	spoofHint string
	shuttingDown bool

	crashTimes []time.Time

	onState func(Status)
}

func New(binPath string, store *config.Store, log *logger.Logger) *Manager {
	job, err := winutil.NewJobObject()
	if err != nil {
		log.Warnf("创建 Windows Job Object 失败: %v", err)
	}
	m := &Manager{
		binPath: binPath,
		store:   store,
		log:     log,
		job:     job,
		state:   StateStopped,
	}
	m.version = m.probeVersion()
	return m
}

func (m *Manager) SetStateHandler(fn func(Status)) {
	m.stateMu.Lock()
	m.onState = fn
	m.stateMu.Unlock()
}

func (m *Manager) BinaryPath() string {
	return m.binPath
}

func (m *Manager) Version() string {
	return m.version
}

func (m *Manager) probeVersion() string {
	if _, err := os.Stat(m.binPath); err != nil {
		return "未找到"
	}
	cmd := exec.Command(m.binPath, "-h")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, _ := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "Welcome to n2n") {
			// e.g. "Welcome to n2n v.3.1.1 for Windows"
			parts := strings.Fields(line)
			for _, p := range parts {
				if strings.HasPrefix(p, "v.") || strings.HasPrefix(p, "v3") {
					return strings.TrimPrefix(p, "v.")
				}
			}
			return line
		}
	}
	return "3.1.1"
}

func (m *Manager) Status() Status {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	cfg := m.store.Get()
	st := Status{
		State:          m.state,
		UDPPort:        cfg.UDPPort,
		ManagementPort: cfg.ManagementPort,
		SpoofEnabled:   cfg.SpoofProtection,
		JobBound:       m.job != nil && m.state == StateRunning,
		Version:        m.version,
		LastError:      m.lastError,
		SpoofHint:      m.spoofHint,
	}
	if m.cur != nil {
		st.PID = m.cur.pid
		st.StartedAt = m.cur.startedAt.Unix()
		st.UDPPort = m.cur.cfg.UDPPort
		st.ManagementPort = m.cur.cfg.ManagementPort
		st.SpoofEnabled = m.cur.cfg.SpoofProtection
		if m.state == StateRunning {
			st.UptimeSec = int64(time.Since(m.cur.startedAt).Seconds())
		}
	}
	return st
}

func (m *Manager) MgmtClient() *mgmt.Client {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	if m.state != StateRunning || m.cur == nil {
		return nil
	}
	return m.cur.mgmtCli
}

func (m *Manager) CheckEnv() EnvCheck {
	cfg := m.store.Get()
	m.stateMu.RLock()
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	running := m.state == StateRunning
	m.stateMu.RUnlock()

	ec := EnvCheck{
		BinaryPath: m.binPath,
		JobBound:   m.job != nil && running,
	}
	if _, err := os.Stat(m.binPath); err == nil {
		ec.BinaryOK = true
	}

	// Check UDP port owners
	owners, err := winutil.FindUDPPids(cfg.UDPPort)
	if err != nil {
		ec.PortOK = true
		ec.PortDetail = "端口检测暂不可用"
	} else {
		var others []winutil.PortOwner
		for _, o := range owners {
			if o.PID != myPID {
				others = append(others, o)
			}
		}
		ec.PortOwners = others
		if len(others) == 0 {
			ec.PortOK = true
			if running {
				ec.PortDetail = fmt.Sprintf("UDP %d 正常独占监听", cfg.UDPPort)
			} else {
				ec.PortDetail = fmt.Sprintf("UDP %d 空闲可用", cfg.UDPPort)
			}
		} else {
			ec.PortOK = false
			names := make([]string, 0, len(others))
			for _, o := range others {
				names = append(names, fmt.Sprintf("%s(%d)", o.Name, o.PID))
			}
			ec.PortDetail = "被占用: " + strings.Join(names, ", ")
		}
	}

	// Check orphan supernode.exe processes
	procs, _ := winutil.FindProcessesByName("supernode.exe")
	var orphans []winutil.PortOwner
	for _, p := range procs {
		if p.PID != myPID {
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

	fw := winutil.CheckFirewall(cfg.UDPPort, m.binPath)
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

// CleanupOrphans terminates any supernode.exe processes not owned by this Manager.
func (m *Manager) CleanupOrphans() int {
	m.stateMu.RLock()
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	m.stateMu.RUnlock()

	procs, err := winutil.FindProcessesByName("supernode.exe")
	if err != nil {
		return 0
	}
	killed := 0
	for _, p := range procs {
		if p.PID == myPID {
			continue
		}
		m.log.Warnf("检测到残留 supernode.exe (PID %d, %s)，正在清理...", p.PID, p.Path)
		if err := winutil.KillPID(p.PID); err == nil {
			killed++
			m.log.Infof("已清理残留进程 PID %d", p.PID)
		} else {
			m.log.Errorf("清理残留进程 PID %d 失败: %v", p.PID, err)
		}
	}
	return killed
}

// Start launches supernode.exe after cleaning up orphans and checking port conflicts.
func (m *Manager) Start() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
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

	if _, err := os.Stat(m.binPath); err != nil {
		msg := fmt.Sprintf("未找到 supernode.exe (%s)", m.binPath)
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return errors.New(msg)
	}

	m.setState(StateStarting, "")
	cfg := m.store.Get()

	// 1. Clean up any orphan supernode.exe processes first (prevents SO_REUSEADDR dual-bind bug!)
	if n := m.CleanupOrphans(); n > 0 {
		time.Sleep(250 * time.Millisecond)
	}

	// 2. Check if UDP port is occupied by any other process
	if owners, err := winutil.FindUDPPids(cfg.UDPPort); err == nil && len(owners) > 0 {
		names := make([]string, 0, len(owners))
		for _, o := range owners {
			names = append(names, fmt.Sprintf("%s (PID %d)", o.Name, o.PID))
		}
		msg := fmt.Sprintf("UDP 端口 %d 已被占用: %s", cfg.UDPPort, strings.Join(names, ", "))
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return errors.New(msg)
	}

	// 3. Build command arguments
	mgmtPass := randomPassword()
	args := []string{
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

	// Log sanitized args (mask management password)
	safeArgs := make([]string, len(args))
	copy(safeArgs, args)
	for i := range safeArgs {
		if safeArgs[i] == "--management-password" && i+1 < len(safeArgs) {
			safeArgs[i+1] = "******"
		}
	}
	m.log.Infof("正在启动 supernode.exe，参数: %s", strings.Join(safeArgs, " "))

	cmd := exec.Command(m.binPath, args...)
	cmd.Dir = filepath.Dir(m.binPath)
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
		msg := fmt.Sprintf("启动 supernode.exe 失败: %v", err)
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
		cmd:       cmd,
		pid:       pid,
		done:      make(chan struct{}),
		mgmtCli:   mgmt.NewClient(cfg.ManagementPort, mgmtPass),
		mgmtPass:  mgmtPass,
		startedAt: time.Now(),
		cfg:       cfg,
	}

	m.stateMu.Lock()
	m.cur = inst
	m.stateMu.Unlock()

	go m.pipeReader(stdout)
	go m.pipeReader(stderr)
	go m.waitProcess(inst)

	// Wait briefly to confirm it didn't exit immediately and management port responds
	deadline := time.Now().Add(2500 * time.Millisecond)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case <-inst.done:
			msg := fmt.Sprintf("supernode.exe 启动后立即退出: %v", inst.waitErr)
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
		if _, err := inst.mgmtCli.QueryTimestamps(); err == nil {
			ready = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	if !ready {
		m.log.Warnf("supernode.exe (PID %d) 已启动，但管理端口 %d 暂未响应", pid, cfg.ManagementPort)
	} else {
		m.log.Infof("supernode.exe 已就绪 (PID %d, UDP %d, 管理端口 127.0.0.1:%d)", pid, cfg.UDPPort, cfg.ManagementPort)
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

		// Detect MAC/IP spoofing rejection and surface a friendly hint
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
	intentional := inst.intentionalStop
	shutting := m.shuttingDown
	if isCur {
		m.cur = nil
	}
	m.stateMu.Unlock()

	if !isCur || intentional || shutting {
		return
	}

	// Unexpected crash!
	m.log.Errorf("supernode.exe (PID %d) 意外退出: %v", inst.pid, inst.waitErr)
	m.setState(StateStopped, fmt.Sprintf("进程意外退出: %v", inst.waitErr))

	cfg := m.store.Get()
	if !cfg.AutoRestart {
		return
	}

	// Rate limit: max 3 restarts in 60 seconds
	now := time.Now()
	var recent []time.Time
	for _, t := range m.crashTimes {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	recent = append(recent, now)
	m.crashTimes = recent

	if len(recent) > 3 {
		msg := "1 分钟内崩溃超过 3 次，已停止自动重启"
		m.log.Error(msg)
		m.setState(StateStopped, msg)
		return
	}

	m.log.Warnf("2 秒后自动重启 supernode.exe (第 %d/3 次)...", len(recent))
	time.Sleep(2 * time.Second)
	_ = m.Start()
}

// Stop gracefully stops the currently owned supernode.exe and waits until it has completely exited.
func (m *Manager) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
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

	inst.intentionalStop = true
	m.setState(StateStopping, "")
	m.log.Infof("正在停止 supernode.exe (PID %d)...", inst.pid)

	// 1. Try graceful shutdown via management port (`w <tag>:1:<pw> stop`)
	if inst.mgmtCli != nil {
		if err := inst.mgmtCli.Stop(); err != nil {
			m.log.Debugf("管理端口优雅停止请求失败，将等待或强制终止: %v", err)
		}
	}

	// 2. Wait up to 5 seconds for exact process exit
	select {
	case <-inst.done:
		m.log.Infof("supernode.exe (PID %d) 已正常退出", inst.pid)
	case <-time.After(5 * time.Second):
		m.log.Warnf("supernode.exe (PID %d) 5 秒内未退出，强制终止该 PID", inst.pid)
		_ = winutil.KillPID(uint32(inst.pid))
		select {
		case <-inst.done:
		case <-time.After(3 * time.Second):
		}
	}

	m.stateMu.Lock()
	if m.cur == inst {
		m.cur = nil
	}
	m.stateMu.Unlock()
	m.setState(StateStopped, "")
	return nil
}

// Restart synchronously stops and then starts supernode.exe.
func (m *Manager) Restart() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	if err := m.stopLocked(); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	return m.startLocked()
}

// Shutdown stops any running supernode, closes the Job Object, and cleans up orphans.
// Safe to call in ANY state (stopped / starting / running / stopping).
func (m *Manager) Shutdown(onStep func(step int)) {
	m.stateMu.Lock()
	m.shuttingDown = true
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
