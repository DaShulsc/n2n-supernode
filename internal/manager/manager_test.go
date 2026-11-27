package manager_test

import (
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
	"n2n-supernode/internal/winutil"
)

func supernodeBin(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "bin", "supernode.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("supernode.exe not found at %s: %v", p, err)
	}
	return p
}

func TestLifecycleMgmtAndNoLeaks(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := store.Get()
	cfg.UDPPort = 17654
	cfg.ManagementPort = 15644
	cfg.SpoofProtection = false // test -M persistence too
	if _, err := store.Update(cfg); err != nil {
		t.Fatal(err)
	}

	// Verify config reload remembers -M switch
	store2, err := config.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if store2.Get().SpoofProtection != false || store2.Get().UDPPort != 17654 {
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

	mgr := manager.New(supernodeBin(t), store2, log)
	defer mgr.Shutdown(nil)

	// 1. Spawn a rogue orphan supernode.exe on the same port BEFORE Start()
	orphan := exec.Command(supernodeBin(t), "-p", "17654", "-t", "15649", "-f")
	orphan.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := orphan.Start(); err != nil {
		t.Fatalf("failed to start orphan: %v", err)
	}
	time.Sleep(400 * time.Millisecond)

	// 2. Start manager: must clean up orphan and become sole UDP 17654 owner
	if err := mgr.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	st := mgr.Status()
	if st.State != manager.StateRunning || st.PID == 0 {
		t.Fatalf("expected running, got %+v", st)
	}
	owners, err := winutil.FindUDPPids(17654)
	if err != nil {
		t.Fatal(err)
	}
	if len(owners) != 1 || owners[0].PID != uint32(st.PID) {
		t.Fatalf("expected sole owner PID %d on UDP 17654, got %+v", st.PID, owners)
	}

	// 3. Management port queries must succeed
	cli := mgr.MgmtClient()
	if cli == nil {
		t.Fatal("MgmtClient is nil while running")
	}
	if _, err := cli.QueryTimestamps(); err != nil {
		t.Fatalf("QueryTimestamps failed: %v", err)
	}
	if _, err := cli.QueryPacketStats(); err != nil {
		t.Fatalf("QueryPacketStats failed: %v", err)
	}
	if _, err := cli.QueryEdges(); err != nil {
		t.Fatalf("QueryEdges failed: %v", err)
	}

	// 4. Rapid concurrent Stop / Restart / Start stress test
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = mgr.Restart()
		}()
		go func() {
			defer wg.Done()
			_ = mgr.Start()
		}()
		wg.Wait()
	}

	// After stress, still at most 1 supernode.exe on UDP 17654
	owners, _ = winutil.FindUDPPids(17654)
	if len(owners) != 1 {
		t.Fatalf("expected exactly 1 owner after stress, got %+v", owners)
	}

	// 5. Stop must completely release port and leave 0 supernode.exe
	if err := mgr.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	time.Sleep(200 * time.Millisecond)
	owners, _ = winutil.FindUDPPids(17654)
	if len(owners) != 0 {
		t.Fatalf("expected 0 owners after Stop, got %+v", owners)
	}
}
