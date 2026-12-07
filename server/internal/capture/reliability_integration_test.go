package capture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func waitStopped(t *testing.T, r *Runtime, s Session, limit time.Duration) Session {
	t.Helper()
	deadline := time.Now().Add(limit)
	for r.IsActive(s.ID) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if r.IsActive(s.ID) {
		t.Fatal("isolated worker did not stop")
	}
	current, err := r.Store.Session(context.Background(), s.ID, s.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	return current
}
func TestWorkerCrashIsVisibleAndDoesNotStopOthers(t *testing.T) {
	store, root := integrationStore(t)
	first := syntheticSession(t, store, Automated)
	second := syntheticSession(t, store, Automated)
	r := fixtureRuntime(t, store, root, first, EmptyRules())
	if err := r.Start(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	process := r.workers[first.ID].cmd.Process
	r.mu.Unlock()
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	current := waitStopped(t, r, first, 10*time.Second)
	if current.State != "failed" || current.Warning == "" {
		t.Fatal("crash falsely reported as complete")
	}
	if !r.IsActive(second.ID) {
		t.Fatal("another worker was affected")
	}
	_ = r.Stop(second.ID)
	waitStopped(t, r, second, 20*time.Second)
}
func TestLeaseLossStopsWithoutBrowserPolling(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	var lost atomic.Bool
	r := fixtureRuntime(t, store, root, s, EmptyRules(), func(r *Runtime) {
		r.Authority = func(context.Context) error {
			if lost.Load() {
				return errors.New("synthetic lost lease")
			}
			return nil
		}
	})
	lost.Store(true)
	current := waitStopped(t, r, s, 12*time.Second)
	if !strings.Contains(current.Warning, "租约") {
		t.Fatal("lease loss warning missing")
	}
	if r.CheckAuthority() == nil {
		t.Fatal("revoked authority reused")
	}
}
func TestBridgeUnavailableStopsAtProductionWatchdogDeadline(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	r := fixtureRuntime(t, store, root, s, EmptyRules())
	r.mu.Lock()
	server := r.workers[s.ID].server
	r.mu.Unlock()
	started := time.Now()
	_ = server.Close()
	current := waitStopped(t, r, s, 78*time.Second)
	if elapsed := time.Since(started); elapsed < 50*time.Second {
		t.Fatal("watchdog production timeout not exercised")
	}
	if current.Warning == "" {
		t.Fatal("lost bridge falsely reported complete")
	}
}
func TestPausedWorkerResumesIntoExplicitInterruption(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	r := fixtureRuntime(t, store, root, s, EmptyRules())
	r.mu.Lock()
	process := r.workers[s.ID].cmd.Process
	r.mu.Unlock()
	if err := process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = process.Signal(syscall.SIGCONT) })
	// Only the disposable proxy process is paused, not macOS or the user's backend.
	time.Sleep(12 * time.Second)
	if err := process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	current := waitStopped(t, r, s, 15*time.Second)
	if current.Warning == "" {
		t.Fatal("long pause silently treated as uninterrupted capture")
	}
}
func TestHistoryDiskQuotaRejectsBeforeLaunching(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	r := NewRuntime(root, store)
	r.DataRoot = t.TempDir()
	file, err := os.Create(filepath.Join(r.DataRoot, "synthetic-quota"))
	if err != nil {
		t.Fatal(err)
	}
	err = file.Truncate(4*1024*1024*1024 + 1)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(context.Background(), s); err != ErrQuota {
		t.Fatal("oversized history accepted", err)
	}
	if r.IsActive(s.ID) {
		t.Fatal("quota rejection launched worker")
	}
}

func TestScopedCrashRecoveryPreservesOtherOwners(t *testing.T) {
	store, _ := integrationStore(t)
	ctx := context.Background()
	active := syntheticSession(t, store, Automated)
	other := syntheticSession(t, store, Automated)
	if err := store.SetState(ctx, active, "running", "", 18080); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(ctx, other, "running", "", 18081); err != nil {
		t.Fatal(err)
	}
	if err := store.recoverSessions(ctx, active.OwnerID); err != nil {
		t.Fatal(err)
	}
	a, _ := store.Session(ctx, active.ID, active.OwnerID)
	b, _ := store.Session(ctx, other.ID, other.OwnerID)
	if a.State != "interrupted" || a.Warning == "" || b.State != "running" {
		t.Fatal("recovery isolation mismatch")
	}
}

func TestMySQLLeaseMutualExclusionAndRelease(t *testing.T) {
	store, _ := integrationStore(t)
	ctx := context.Background()
	first, err := store.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := store.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	key := "capture-isolated-test-" + strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", "")
	defer first.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", key)
	defer second.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", key)
	var locked int
	if err := first.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", key).Scan(&locked); err != nil || locked != 1 {
		t.Fatal("initial fixture lease", err)
	}
	if err := second.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", key).Scan(&locked); err != nil || locked != 0 {
		t.Fatal("second owner acquired active lease", err)
	}
	if _, err := first.ExecContext(ctx, "SELECT RELEASE_LOCK(?)", key); err != nil {
		t.Fatal(err)
	}
	if err := second.QueryRowContext(ctx, "SELECT GET_LOCK(?,0)", key).Scan(&locked); err != nil || locked != 1 {
		t.Fatal("released lease unavailable", err)
	}
}
