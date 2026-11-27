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
	AppVersion = "2.0.0"
	AppAuthor  = "M_DaShu"
)

type MetricsSnapshot struct {
	Nodes        []mgmt.Edge      `json:"nodes"`
	NodeCount    int              `json:"node_count"`
	CommCount    int              `json:"comm_count"`
	FwdRate      float64          `json:"fwd_rate"`   // packets/sec
	RegRate      float64          `json:"reg_rate"`   // packets/sec
	TotalFwd     uint64           `json:"total_fwd"`  // forward + broadcast packets
	TotalReg     uint64           `json:"total_reg"`  // register_super packets
	Errors       uint64           `json:"errors"`
	UptimeSec    int64            `json:"uptime_sec"`
	PID          int              `json:"pid"`
	State        manager.State    `json:"state"`
	Stats        mgmt.PacketStats `json:"stats"`
	LogDropped   uint64           `json:"log_dropped"`
}

type AppInfo struct {
	Name             string `json:"name"`
	Version          string `json:"version"`
	Author           string `json:"author"`
	SupernodeVersion string `json:"supernode_version"`
	BaseDir          string `json:"base_dir"`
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

	mu           sync.RWMutex
	lastMetrics  MetricsSnapshot
	prevStats    mgmt.PacketStats
	prevStatsAt  time.Time
	hasPrevStats bool
}

func resolveBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		// If running via `go run` in temp dir, use cwd instead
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

	binPath := filepath.Join(baseDir, "bin", "supernode.exe")
	mgr := manager.New(binPath, store, log)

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

	// Push batched logs every 200ms to UI
	a.log.SetBatchHandler(func(batch []logger.Entry) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "logs:batch", batch)
		}
	})

	// Push state changes to UI and update tray tooltip
	a.mgr.SetStateHandler(func(st manager.Status) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "service:state", st)
		}
		if st.State == manager.StateStopped {
			a.mu.Lock()
			a.hasPrevStats = false
			a.lastMetrics = MetricsSnapshot{State: st.State, LogDropped: a.log.Dropped()}
			a.mu.Unlock()
		}
		a.updateTrayTooltip(st)
	})

	// Start Windows system tray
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
			switch st.State {
			case manager.StateRunning:
				return fmt.Sprintf("运行中 · UDP %d · %d 个节点", st.UDPPort, cnt), true, false
			case manager.StateStarting:
				return "正在启动...", false, true
			case manager.StateStopping:
				return "正在停止...", true, true
			default:
				return "服务已停止", false, false
			}
		},
	})

	// Start background metrics poller
	bgCtx, cancel := context.WithCancel(context.Background())
	a.bgCancel = cancel
	a.bgWG.Add(1)
	go a.pollLoop(bgCtx)

	// Optional auto-start service on app open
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
	// Safety net in case Wails shuts down without ExitAll
	if !a.exiting.Load() {
		a.performExit(nil)
	}
}

func (a *App) updateTrayTooltip(st manager.Status) {
	if a.trayIcon == nil {
		return
	}
	switch st.State {
	case manager.StateRunning:
		a.mu.RLock()
		cnt := a.lastMetrics.NodeCount
		a.mu.RUnlock()
		a.trayIcon.SetTooltip(fmt.Sprintf("%s - 运行中 (UDP %d · %d 节点)", AppName, st.UDPPort, cnt))
	case manager.StateStarting:
		a.trayIcon.SetTooltip(AppName + " - 正在启动...")
	case manager.StateStopping:
		a.trayIcon.SetTooltip(AppName + " - 正在停止...")
	default:
		a.trayIcon.SetTooltip(AppName + " - 已停止")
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
	cli := a.mgr.MgmtClient()

	snap := MetricsSnapshot{
		State:      st.State,
		PID:        st.PID,
		UptimeSec:  st.UptimeSec,
		LogDropped: a.log.Dropped(),
	}

	if st.State == manager.StateRunning && cli != nil {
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
			// Carry previous nodes if not querying edges this second
			if !queryEdges {
				snap.Nodes = a.lastMetrics.Nodes
				snap.NodeCount = a.lastMetrics.NodeCount
				snap.CommCount = a.lastMetrics.CommCount
			}
			a.mu.Unlock()
		}

		if queryEdges {
			if edges, err := cli.QueryEdges(); err == nil {
				comms := make(map[string]struct{})
				for _, e := range edges {
					if e.Community != "" && e.Community != "-/-" {
						comms[e.Community] = struct{}{}
					}
				}
				snap.Nodes = edges
				snap.NodeCount = len(edges)
				snap.CommCount = len(comms)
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
		Name:             AppName,
		Version:          AppVersion,
		Author:           AppAuthor,
		SupernodeVersion: a.mgr.Version(),
		BaseDir:          a.baseDir,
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

func (a *App) CleanupOrphans() int {
	return a.mgr.CleanupOrphans()
}

func (a *App) AllowFirewall() (manager.EnvCheck, error) {
	cfg := a.store.Get()
	a.log.Infof("正在请求管理员权限添加防火墙放行规则 (UDP %d)...", cfg.UDPPort)
	if err := winutil.AllowFirewallElevated(cfg.UDPPort, a.mgr.BinaryPath()); err != nil {
		a.log.Warnf("防火墙放行未完成: %v", err)
		return a.mgr.CheckEnv(), err
	}
	// Give netsh a moment to commit the rule
	time.Sleep(1200 * time.Millisecond)
	ec := a.mgr.CheckEnv()
	if ec.FirewallOK {
		a.log.Infof("防火墙已成功放行 UDP %d", cfg.UDPPort)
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

// ExitAll terminates supernode, closes Job Object, stops all background goroutines,
// removes tray icon, flushes logs to disk, and exits the application cleanly.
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

		// Steps 0, 1, 2: stop supernode, wait/kill, close Job Object & orphans
		a.mgr.Shutdown(emit)

		// Step 3: stop polling goroutine
		if emit != nil {
			emit(3)
		}
		if a.bgCancel != nil {
			a.bgCancel()
		}
		a.bgWG.Wait()

		// Step 4: remove tray icon and flush log buffer
		if emit != nil {
			emit(4)
		}
		if a.trayIcon != nil {
			a.trayIcon.Close()
		}
		a.log.Info("所有线程与子进程已清理完毕，正在退出程序")
		a.log.Close()

		// Step 5: quit Wails
		if emit != nil {
			emit(5)
			time.Sleep(150 * time.Millisecond)
		}
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	})
}
