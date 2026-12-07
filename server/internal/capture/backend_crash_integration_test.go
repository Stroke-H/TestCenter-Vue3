package capture

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A disposable control backend, not the user's running platform process.
func TestCaptureBackendCrashHelper(t *testing.T) {
	if os.Getenv("CAPTURE_BACKEND_HELPER") != "yes" {
		t.Skip("subprocess fixture only")
	}
	store, root := integrationStore(t)
	s := Session{ID: os.Getenv("CAPTURE_SESSION_ID"), OwnerID: os.Getenv("CAPTURE_OWNER_ID")}
	if !validSessionID(s.ID) || !strings.HasPrefix(s.OwnerID, "capture-test-") {
		t.Fatal("invalid helper fixture")
	}
	r := NewRuntime(root, store)
	r.DataRoot = os.Getenv("CAPTURE_DATA_ROOT")
	if err := r.Start(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		current, err := store.Session(context.Background(), s.ID, s.OwnerID)
		if err == nil && current.State == "running" {
			fmt.Printf("CAPTURE_READY %d\n", current.ProxyPort)
			select {} // Parent kills only this registered subprocess.
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("helper did not become ready")
}
func TestActualControlBackendCrashLeavesNoOrphanProxy(t *testing.T) {
	store, _ := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	dataRoot := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCaptureBackendCrashHelper$")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR"), "TESTCENTER_CAPTURE_INTEGRATION=1", "CAPTURE_BACKEND_HELPER=yes", "CAPTURE_SESSION_ID=" + s.ID, "CAPTURE_OWNER_ID=" + s.OwnerID, "CAPTURE_DATA_ROOT=" + dataRoot}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			if strings.HasPrefix(scanner.Text(), "CAPTURE_READY ") {
				ready <- strings.TrimPrefix(scanner.Text(), "CAPTURE_READY ")
				return
			}
		}
		ready <- ""
	}()
	var port string
	select {
	case port = <-ready:
	case <-time.After(20 * time.Second):
		t.Fatal("helper startup timeout")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number <= 0 {
		t.Fatal("helper startup failed")
	}
	listening := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			listening = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !listening {
		t.Fatal("helper proxy never listened")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	// No polling endpoint remains to tell the proxy to stop. Keep the real 60s watchdog.
	started := time.Now()
	closed := false
	for time.Since(started) < 78*time.Second {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 200*time.Millisecond)
		if err != nil {
			closed = true
			break
		}
		conn.Close()
		time.Sleep(250 * time.Millisecond)
	}
	if !closed {
		t.Fatal("orphan proxy survived crashed backend")
	}
	// A broken inherited stdout pipe may stop the worker earlier. The separate
	// bridge-unavailable test exercises the full production 60s watchdog.
	t.Logf("proxy exited after control-process crash in %s", time.Since(started).Round(time.Millisecond))
	raw, err := os.ReadFile(dataRoot + "/sessions/" + s.ID + "/health.json")
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		Warning  string
		Complete bool
	}
	if json.Unmarshal(raw, &health) != nil {
		t.Fatal("invalid integrity marker")
	}
	if err := store.recoverSessions(context.Background(), s.OwnerID); err != nil {
		t.Fatal(err)
	}
	current, err := store.Session(context.Background(), s.ID, s.OwnerID)
	if err != nil || current.State != "interrupted" || current.Warning == "" {
		t.Fatal("crashed backend not recovered as interrupted")
	}
}
