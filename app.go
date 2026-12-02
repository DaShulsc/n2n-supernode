package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"n2n-supernode/internal/config"
	"n2n-supernode/internal/logger"
	"n2n-supernode/internal/manager"
	"n2n-supernode/internal/mgmt"
	"n2n-supernode/internal/tray"
	"n2n-supernode/internal/winutil"
)

const (
	AppName    = "N2N 超级节点"
	AppVersion = "2.2.1"
	AppAuthor  = "M_DaShu"
	GitHubURL  = "https://github.com/DaShulsc/n2n-supernode"
)

// UnifiedNode represents a connected edge for either v3 or n2n6.
type UnifiedNode struct {
	Community string  `json:"community"`
	IP4Addr   string  `json:"ip4addr"`
	MACAddr   string  `json:"macaddr"`
	SockAddr  string  `json:"sockaddr"`
	Proto     string  `json:"proto"`     // v3: UDP/TCP
	LastAgo   int64   `json:"last_ago"`  // v3: seconds since last heartbeat
	Version   string  `json:"version"`   // n2n6
	OS        string  `json:"os"`        // n2n6
	NATType   string  `json:"nat_type"`  // n2n6
	IsRelay   bool    `json:"is_relay"`  // n2n6
	CommKBps  float64 `json:"comm_kbps"` // n2n6
	Comm24hGB float64 `json:"comm_24h_gb"`
	Comm30dGB float64 `json:"comm_30d_gb"`
}

type MetricsSnapshot struct {
	Core       string           `json:"core"`
	Nodes      []UnifiedNode    `json:"nodes"`
	NodeCount  int              `json:"node_count"`
	CommCount  int              `json:"comm_count"`
	IPv6Count  int              `json:"ipv6_count"`
	FwdRate    float64          `json:"fwd_rate"`   // v3: pkt/s
	RegRate    float64          `json:"reg_rate"`   // v3: pkt/s
	TotalFwd   uint64           `json:"total_fwd"`  // v3: forward+broadcast pkts
	TotalReg   uint64           `json:"total_reg"`  // v3: register_super pkts
	TotalKBps  float64          `json:"total_kbps"` // n2n6: KB/s
	Total24hGB float64          `json:"total_24h_gb"`
	Total30dGB float64          `json:"total_30d_gb"`
	NATCounts  map[string]int   `json:"nat_counts"`
	Errors     uint64           `json:"errors"`
	UptimeSec  int64            `json:"uptime_sec"`
	PID        int              `json:"pid"`
	State      manager.State    `json:"state"`
	Stats      mgmt.PacketStats `json:"stats"`
	LogDropped uint64           `json:"log_dropped"`
}

type AppInfo struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	GitHubURL   string `json:"github_url"`
	V3Version   string `json:"v3_version"`
	N2N6Version string `json:"n2n6_version"`
	BaseDir     string `json:"base_dir"`
}

type App struct {
	ctx      context.Context
	baseDir  string
	store    *config.Store
	log      *logger.Logger
	mgr      *manager.Manager
	trayIcon *tray.Tray

	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	exiting  atomic.Bool
	exitOnce sync.Once

	mu                sync.RWMutex
	lastMetrics       MetricsSnapshot
	metricsFailStreak int
	prevStats         mgmt.PacketStats
	prevStatsAt       time.Time
	hasPrevStats      bool
}

func resolveBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if !strings.Contains(strings.ToLower(dir), "go-build") {
			return dir
		}
	}
	cwd, err := os.Getwd()
	if err == nil {
		return cwd
	}
	return "."
}

func NewApp() (*App, error) {
	baseDir := resolveBaseDir()
	store, err := config.NewStore(baseDir)
	if err != nil {
		return nil, fmt.Errorf("初始化配置失败: %w", err)
	}
	cfg := store.Get()
	log, err := logger.New(logger.Options{
		Dir:        filepath.Join(baseDir, "logs"),
		Level:      cfg.LogLevel,
		MaxSizeMB:  cfg.LogMaxSizeMB,
		MaxBackups: cfg.LogMaxBackups,
		UIBuffer:   cfg.LogUIBuffer,
		RecordRaw:  cfg.RecordRawLog,
	})
	if err != nil {
		return nil, fmt.Errorf("初始化日志失败: %w", err)
	}

	mgr := manager.New(baseDir, store, log)

	return &App{
		baseDir: baseDir,
		store:   store,
		log:     log,
		mgr:     mgr,
	}, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.log.Infof("%s v%s 启动 (制作人: %s) · 绿色目录: %s", AppName, AppVersion, AppAuthor, a.baseDir)

	a.log.SetBatchHandler(func(batch []logger.Entry) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "logs:batch", batch)
		}
	})

	a.mgr.SetStateHandler(func(st manager.Status) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "service:state", st)
		}
		if st.State == manager.StateStopped {
			a.mu.Lock()
			a.hasPrevStats = false
			a.metricsFailStreak = 0
			a.lastMetrics = MetricsSnapshot{
				Core:       st.Core,
				State:      st.State,
				LogDropped: a.log.Dropped(),
				NATCounts:  map[string]int{},
			}
			a.mu.Unlock()
		}
		a.updateTrayTooltip(st)
	})

	a.trayIcon = tray.Start(tray.Callbacks{
		OnOpen: func() {
			a.ShowWindow()
		},
		OnToggle: func() {
			st := a.mgr.Status()
			if st.State == manager.StateRunning {
				_ = a.mgr.Stop()
			} else if st.State == manager.StateStopped {
				_ = a.mgr.Start()
			}
		},
		OnRestart: func() {
			_ = a.mgr.Restart()
		},
		OnExitAll: func() {
			a.ShowWindow()
			a.ExitAll()
		},
		StatusLabel: func() (string, bool, bool) {
			st := a.mgr.Status()
			a.mu.RLock()
			cnt := a.lastMetrics.NodeCount
			a.mu.RUnlock()
			coreTag := "n2n v3"
			if st.Core == config.CoreN2N6 {
				coreTag = "n2n6"
			}
			switch st.State {
			case manager.StateRunning:
				return fmt.Sprintf("[%s] 运行中 · UDP %d · %d 节点", coreTag, st.UDPPort, cnt), true, false
			case manager.StateStarting:
				return fmt.Sprintf("[%s] 正在启动...", coreTag), false, true
			case manager.StateStopping:
				return fmt.Sprintf("[%s] 正在停止...", coreTag), true, true
			default:
				return fmt.Sprintf("[%s] 服务已停止", coreTag), false, false
			}
		},
	})

	bgCtx, cancel := context.WithCancel(context.Background())
	a.bgCancel = cancel
	a.bgWG.Add(1)
	go a.pollLoop(bgCtx)

	if a.store.Get().AutoStartSvc {
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = a.mgr.Start()
		}()
	}
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.exiting.Load() {
		return false
	}
	cfg := a.store.Get()
	switch cfg.CloseAction {
	case "tray":
		a.HideToTray()
		return true
	case "exit":
		go a.ExitAll()
		return true
	default:
		runtime.EventsEmit(ctx, "app:close-requested")
		return true
	}
}

func (a *App) shutdown(ctx context.Context) {
	if !a.exiting.Load() {
		a.performExit(nil)
	}
}

func (a *App) updateTrayTooltip(st manager.Status) {
	if a.trayIcon == nil {
		return
	}
	coreTag := "v3"
	if st.Core == config.CoreN2N6 {
		coreTag = "n2n6"
	}
	switch st.State {
	case manager.StateRunning:
		a.mu.RLock()
		cnt := a.lastMetrics.NodeCount
		a.mu.RUnlock()
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 运行中 (UDP %d · %d 节点)", AppName, coreTag, st.UDPPort, cnt))
	case manager.StateStarting:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 正在启动...", AppName, coreTag))
	case manager.StateStopping:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 正在停止...", AppName, coreTag))
	default:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 已停止", AppName, coreTag))
	}
}

func (a *App) pollLoop(ctx context.Context) {
	defer a.bgWG.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	tick := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick++
			a.collectMetrics(tick%2 == 0)
		}
	}
}

func (a *App) collectMetrics(queryEdges bool) {
	st := a.mgr.Status()
	snap := MetricsSnapshot{
		Core:       st.Core,
		State:      st.State,
		PID:        st.PID,
		UptimeSec:  st.UptimeSec,
		LogDropped: a.log.Dropped(),
		NATCounts:  map[string]int{},
	}

	if st.State == manager.StateRunning {
		if st.Core == config.CoreN2N6 {
			if n6, err := mgmt.QueryN2N6(mgmt.N2N6DefaultMgmtPort); err == nil {
				nodes := make([]UnifiedNode, 0, len(n6.Nodes))
				ipv6Cnt := 0
				for _, e := range n6.Nodes {
					if strings.Contains(e.SockAddr, "[") {
						ipv6Cnt++
					}
					nodes = append(nodes, UnifiedNode{
						Community: e.Community,
						IP4Addr:   e.IP4Addr,
						MACAddr:   e.MACAddr,
						SockAddr:  e.SockAddr,
						Version:   e.Version,
						OS:        e.OS,
						NATType:   e.NATType,
						IsRelay:   e.IsRelay,
						CommKBps:  e.CommKBps,
						Comm24hGB: e.Comm24hGB,
						Comm30dGB: e.Comm30dGB,
					})
				}
				snap.Nodes = nodes
				snap.NodeCount = len(nodes)
				snap.CommCount = n6.CommCount
				snap.IPv6Count = ipv6Cnt
				snap.TotalKBps = n6.TotalKBps
				snap.Total24hGB = n6.Total24hGB
				snap.Total30dGB = n6.Total30dGB
				snap.NATCounts = n6.NATCounts
				snap.Errors = n6.Errors
				a.mu.Lock()
				a.metricsFailStreak = 0
				a.mu.Unlock()
			} else {
				// Smooth over 1-2 transient timeouts without flicker; clear stale data after >=3 consecutive failures
				a.mu.Lock()
				a.metricsFailStreak++
				if a.metricsFailStreak < 3 && a.lastMetrics.Core == config.CoreN2N6 {
					snap.Nodes = a.lastMetrics.Nodes
					snap.NodeCount = a.lastMetrics.NodeCount
					snap.CommCount = a.lastMetrics.CommCount
					snap.IPv6Count = a.lastMetrics.IPv6Count
					snap.TotalKBps = a.lastMetrics.TotalKBps
					snap.Total24hGB = a.lastMetrics.Total24hGB
					snap.Total30dGB = a.lastMetrics.Total30dGB
					snap.NATCounts = a.lastMetrics.NATCounts
					snap.Errors = a.lastMetrics.Errors
				}
				a.mu.Unlock()
			}
		} else if cli := a.mgr.MgmtClient(); cli != nil {
			if ps, err := cli.QueryPacketStats(); err == nil {
				now := time.Now()
				totalFwd := ps.ForwardPkt + ps.BroadcastPkt
				snap.Stats = ps
				snap.TotalFwd = totalFwd
				snap.TotalReg = ps.RegSuperPkt
				snap.Errors = ps.Errors

				a.mu.Lock()
				if a.hasPrevStats {
					dt := now.Sub(a.prevStatsAt).Seconds()
					if dt > 0.1 {
						prevFwd := a.prevStats.ForwardPkt + a.prevStats.BroadcastPkt
						if totalFwd >= prevFwd {
							snap.FwdRate = float64(totalFwd-prevFwd) / dt
						}
						if ps.RegSuperPkt >= a.prevStats.RegSuperPkt {
							snap.RegRate = float64(ps.RegSuperPkt-a.prevStats.RegSuperPkt) / dt
						}
					}
				}
				a.prevStats = ps
				a.prevStatsAt = now
				a.hasPrevStats = true
				if !queryEdges && a.lastMetrics.Core == config.CoreV3 {
					snap.Nodes = a.lastMetrics.Nodes
					snap.NodeCount = a.lastMetrics.NodeCount
					snap.CommCount = a.lastMetrics.CommCount
				}
				a.mu.Unlock()
			} else if !queryEdges {
				a.mu.RLock()
				if a.lastMetrics.Core == config.CoreV3 {
					snap.Nodes = a.lastMetrics.Nodes
					snap.NodeCount = a.lastMetrics.NodeCount
					snap.CommCount = a.lastMetrics.CommCount
				}
				a.mu.RUnlock()
			}

			if queryEdges {
				if edges, err := cli.QueryEdges(); err == nil {
					comms := make(map[string]struct{})
					nodes := make([]UnifiedNode, 0, len(edges))
					for _, e := range edges {
						if e.Community != "" && e.Community != "-/-" {
							comms[e.Community] = struct{}{}
						}
						nodes = append(nodes, UnifiedNode{
							Community: e.Community,
							IP4Addr:   e.IP4Addr,
							MACAddr:   e.MACAddr,
							SockAddr:  e.SockAddr,
							Proto:     e.Proto,
							LastAgo:   e.LastAgo,
						})
					}
					snap.Nodes = nodes
					snap.NodeCount = len(nodes)
					snap.CommCount = len(comms)
					a.mu.Lock()
					a.metricsFailStreak = 0
					a.mu.Unlock()
				} else {
					a.mu.Lock()
					a.metricsFailStreak++
					if a.metricsFailStreak < 3 && a.lastMetrics.Core == config.CoreV3 {
						snap.Nodes = a.lastMetrics.Nodes
						snap.NodeCount = a.lastMetrics.NodeCount
						snap.CommCount = a.lastMetrics.CommCount
					}
					a.mu.Unlock()
				}
			}
		}
	}

	a.mu.Lock()
	a.lastMetrics = snap
	a.mu.Unlock()

	if st.State == manager.StateRunning && queryEdges {
		a.updateTrayTooltip(st)
	}
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "metrics:update", snap)
	}
}

// ==================== Methods exposed to Frontend ====================

func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Name:        AppName,
		Version:     AppVersion,
		Author:      AppAuthor,
		GitHubURL:   GitHubURL,
		V3Version:   a.mgr.VersionFor(config.CoreV3),
		N2N6Version: a.mgr.VersionFor(config.CoreN2N6),
		BaseDir:     a.baseDir,
	}
}

func (a *App) OpenAuthorGitHub() {
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, GitHubURL)
	}
}

func (a *App) GetConfig() config.Config {
	return a.store.Get()
}

func (a *App) SaveConfig(next config.Config) (config.Config, error) {
	saved, err := a.store.Update(next)
	if err != nil {
		return saved, err
	}
	a.log.UpdateOptions(saved.LogLevel, saved.LogMaxSizeMB, saved.LogMaxBackups, saved.LogUIBuffer, saved.RecordRawLog)
	a.log.Debug("配置已保存到本地")
	return saved, nil
}

func (a *App) GetStatus() manager.Status {
	return a.mgr.Status()
}

func (a *App) GetMetrics() MetricsSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastMetrics
}

func (a *App) CheckEnv() manager.EnvCheck {
	return a.mgr.CheckEnv()
}

func (a *App) StartService() error {
	return a.mgr.Start()
}

func (a *App) StopService() error {
	return a.mgr.Stop()
}

func (a *App) RestartService() error {
	return a.mgr.Restart()
}

// SwitchCore stops the old core (if running), verifies complete exit & port release,
// saves the new core selection, and starts the new core if the old one was running.
func (a *App) SwitchCore(targetCore string) error {
	_, err := a.mgr.SwitchCore(targetCore, func(step int) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "core:switch-step", step)
		}
	})
	return err
}

func (a *App) CleanupOrphans() int {
	return a.mgr.CleanupOrphans()
}

// ClearPortOccupation forcefully kills processes occupying the configured UDP ports and returns updated EnvCheck.
func (a *App) ClearPortOccupation() (manager.EnvCheck, error) {
	_, err := a.mgr.ClearPortOccupiers()
	return a.mgr.CheckEnv(), err
}

func (a *App) AllowFirewall() (manager.EnvCheck, error) {
	cfg := a.store.Get()
	ports := cfg.ActivePorts()
	a.log.Infof("正在请求管理员权限添加 [%s] 防火墙放行规则 (UDP/TCP %v)...", cfg.ActiveCore, ports)
	if err := winutil.AllowFirewallElevated(cfg.ActiveCore, ports, a.mgr.BinaryPath()); err != nil {
		a.log.Warnf("防火墙放行未完成: %v", err)
		return a.mgr.CheckEnv(), err
	}
	time.Sleep(1200 * time.Millisecond)
	ec := a.mgr.CheckEnv()
	if ec.FirewallOK {
		a.log.Infof("防火墙已成功放行 [%s] UDP/TCP %v", cfg.ActiveCore, ports)
	}
	return ec, nil
}

func (a *App) GetRecentLogs() []logger.Entry {
	return a.log.Recent()
}

func (a *App) ClearLogs() {
	a.log.ClearUI()
}

func (a *App) OpenLogDir() error {
	return winutil.OpenFolder(a.log.Dir())
}

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	winutil.BringWindowToFront(AppName)
}

func (a *App) HideToTray() {
	if a.ctx == nil {
		return
	}
	runtime.WindowHide(a.ctx)
	a.log.Info("主窗口已最小化到托盘")
}

func (a *App) MinimizeWindow() {
	if a.ctx != nil {
		runtime.WindowMinimise(a.ctx)
	}
}

func (a *App) ToggleMaximise() {
	if a.ctx != nil {
		runtime.WindowToggleMaximise(a.ctx)
	}
}

func (a *App) RequestClose() {
	if a.ctx == nil {
		return
	}
	cfg := a.store.Get()
	switch cfg.CloseAction {
	case "tray":
		a.HideToTray()
	case "exit":
		go a.ExitAll()
	default:
		runtime.EventsEmit(a.ctx, "app:close-requested")
	}
}

func (a *App) ExitAll() {
	go a.performExit(func(step int) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "app:exit-step", step)
		}
	})
}

func (a *App) performExit(emit func(int)) {
	a.exitOnce.Do(func() {
		a.exiting.Store(true)
		a.log.Info("收到全部退出指令，开始清理所有进程与后台线程...")

		a.mgr.Shutdown(emit)

		if emit != nil {
			emit(3)
		}
		if a.bgCancel != nil {
			a.bgCancel()
		}
		a.bgWG.Wait()

		if emit != nil {
			emit(4)
		}
		if a.trayIcon != nil {
			a.trayIcon.Close()
		}
		a.log.Info("所有线程与子进程已清理完毕，正在退出程序")
		a.log.Close()

		if emit != nil {
			emit(5)
			time.Sleep(150 * time.Millisecond)
		}
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	})
}
