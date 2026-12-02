package manager_test

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"n2n-supernode/internal/config"
	"n2n-supernode/internal/logger"
	"n2n-supernode/internal/manager"
	"n2n-supernode/internal/mgmt"
	"n2n-supernode/internal/winutil"
)

func appRoot(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		filepath.Join("bin", "n2n-v3", "supernode.exe"),
		filepath.Join("bin", "n2n6", "supernode.exe"),
	} {
		if _, err := os.Stat(filepath.Join(p, rel)); err != nil {
			t.Fatalf("core binary missing: %s (%v)", rel, err)
		}
	}
	return p
}

func TestDualCoreSwitchAndZeroLeaks(t *testing.T) {
	dir := t.TempDir()
	// Copy bin/ into temp dir or use appRoot for binaries with temp config/logs?
	// manager.New uses baseDir/bin/... so let's symlink/copy bin into dir.
	root := appRoot(t)
	for _, sub := range []string{"n2n-v3", "n2n6"} {
		dstDir := filepath.Join(dir, "bin", sub)
		if err := os.MkdirAll(dstDir, 0755); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root, "bin", sub, "supernode.exe"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dstDir, "supernode.exe"), data, 0755); err != nil {
			t.Fatal(err)
		}
	}

	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	cfg.ActiveCore = config.CoreV3
	cfg.UDPPort = 17654
	cfg.ManagementPort = 15644
	cfg.SpoofProtection = false
	cfg.N2N6.UDPPort = 17654
	cfg.N2N6.IPMode = "dual"
	cfg.N2N6.StatsLimit = true
	if _, err := store.Update(cfg); err != nil {
		t.Fatal(err)
	}

	// Verify reload remembers dual-core settings
	store2, err := config.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if store2.Get().SpoofProtection != false || store2.Get().N2N6.UDPPort != 17654 {
		t.Fatalf("config did not persist: %+v", store2.Get())
	}

	log, err := logger.New(logger.Options{
		Dir:        filepath.Join(dir, "logs"),
		Level:      "DEBUG",
		MaxSizeMB:  5,
		MaxBackups: 3,
		UIBuffer:   500,
		RecordRaw:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	mgr := manager.New(dir, store2, log)
	defer mgr.Shutdown(nil)

	// 1. Spawn a rogue orphan supernode.exe on port 17654 BEFORE Start()
	orphan := exec.Command(filepath.Join(dir, "bin", "n2n-v3", "supernode.exe"), "-p", "17654", "-t", "15649", "-f")
	orphan.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := orphan.Start(); err != nil {
		t.Fatalf("failed to start orphan: %v", err)
	}
	time.Sleep(350 * time.Millisecond)

	// 2. Start v3: must clean up orphan and become sole owner of 17654
	if err := mgr.Start(); err != nil {
		t.Fatalf("v3 Start failed: %v", err)
	}
	stV3 := mgr.Status()
	if stV3.State != manager.StateRunning || stV3.Core != config.CoreV3 {
		t.Fatalf("expected v3 running, got %+v", stV3)
	}
	owners, _ := winutil.FindUDPPids(17654)
	if len(owners) != 1 || owners[0].PID != uint32(stV3.PID) {
		t.Fatalf("expected sole v3 PID %d on 17654, got %+v", stV3.PID, owners)
	}

	// 3. Live SwitchCore: v3 -> n2n6 on the EXACT SAME port 17654!
	var steps []int
	wasRunning, err := mgr.SwitchCore(config.CoreN2N6, func(step int) {
		steps = append(steps, step)
	})
	if err != nil {
		t.Fatalf("SwitchCore(n2n6) failed: %v", err)
	}
	if !wasRunning || len(steps) < 3 {
		t.Fatalf("expected running handoff steps, wasRunning=%v steps=%v", wasRunning, steps)
	}
	stN6 := mgr.Status()
	if stN6.State != manager.StateRunning || stN6.Core != config.CoreN2N6 || stN6.PID == stV3.PID {
		t.Fatalf("expected new n2n6 PID running, got %+v (old v3 PID %d)", stN6, stV3.PID)
	}
	// Verify n2n6 is SOLE owner of BOTH 17654 and 17655 (NAT check port)
	for _, p := range []int{17654, 17655} {
		o, _ := winutil.FindUDPPids(p)
		if len(o) != 1 || o[0].PID != uint32(stN6.PID) {
			t.Fatalf("expected sole n2n6 PID %d on UDP %d, got %+v", stN6.PID, p, o)
		}
	}
	// Verify n2n6 management port 5646 responds & parses
	if _, err := mgmt.QueryN2N6(mgmt.N2N6DefaultMgmtPort); err != nil {
		t.Fatalf("QueryN2N6 failed: %v", err)
	}

	// 4. Live SwitchCore back: n2n6 -> v3!
	if _, err := mgr.SwitchCore(config.CoreV3, nil); err != nil {
		t.Fatalf("SwitchCore(v3) failed: %v", err)
	}
	stV3Again := mgr.Status()
	if stV3Again.State != manager.StateRunning || stV3Again.Core != config.CoreV3 {
		t.Fatalf("expected v3 running after switch back, got %+v", stV3Again)
	}
	// Verify 17655 (n2n6 NAT port) is completely free and 17654 has ONLY v3
	if o55, _ := winutil.FindUDPPids(17655); len(o55) != 0 {
		t.Fatalf("expected 17655 released after leaving n2n6, got %+v", o55)
	}
	if o54, _ := winutil.FindUDPPids(17654); len(o54) != 1 || o54[0].PID != uint32(stV3Again.PID) {
		t.Fatalf("expected sole v3 PID %d on 17654, got %+v", stV3Again.PID, o54)
	}
	if _, err := mgr.MgmtClient().QueryEdges(); err != nil {
		t.Fatalf("v3 QueryEdges failed after switch back: %v", err)
	}

	// 5. Concurrent switch stress test
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = mgr.SwitchCore(config.CoreN2N6, nil)
	}()
	go func() {
		defer wg.Done()
		_ = mgr.Restart()
	}()
	wg.Wait()

	// 6. Stop must leave 0 supernode processes and 0 owners on 17654/17655
	if err := mgr.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	for _, p := range []int{17654, 17655} {
		if o, _ := winutil.FindUDPPids(p); len(o) != 0 {
			t.Fatalf("expected 0 owners on %d after Stop, got %+v", p, o)
		}
	}
}

func TestFindUDPPidsIPv6(t *testing.T) {
	conn, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6loopback, Port: 0})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer conn.Close()

	port := conn.LocalAddr().(*net.UDPAddr).Port
	owners, err := winutil.FindUDPPids(port)
	if err != nil {
		t.Fatalf("FindUDPPids(%d) error: %v", port, err)
	}
	myPID := uint32(os.Getpid())
	found := false
	for _, o := range owners {
		if o.PID == myPID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected FindUDPPids to detect IPv6 UDP listener PID %d on port %d, got %+v", myPID, port, owners)
	}
}
