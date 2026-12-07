package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const soakBodyBytes = 128 * 1024
const soakRequestLimit = 128

// A relay enforces the traffic budget independently of k6 options. Its only
// upstream client points at this test's proxy + httptest server, never a URL
// supplied by the browser, environment, request path or captured metadata.
func soakRelay(client *http.Client, target string, payload []byte, attempts, completed *atomic.Int64) http.Handler {
	expected := sha256.Sum256(payload)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.URL.Path != "/capture-soak-fixture/probe" || req.URL.RawQuery != "" {
			w.WriteHeader(400)
			return
		}
		id := attempts.Add(1)
		if id > soakRequestLimit {
			w.WriteHeader(429)
			return
		}
		upstream, err := http.NewRequestWithContext(req.Context(), "GET", fmt.Sprintf("%s/synthetic/%d", target, id), nil)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		response, err := client.Do(upstream)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer response.Body.Close()
		digest := sha256.New()
		n, err := io.Copy(digest, io.LimitReader(response.Body, int64(len(payload)+1)))
		if err != nil || response.StatusCode != 200 || n != int64(len(payload)) || !bytes.Equal(digest.Sum(nil), expected[:]) {
			w.WriteHeader(502)
			return
		}
		completed.Add(1)
		w.WriteHeader(204)
	})
}
func TestCaptureSoak60SecondsDataArchiveAndMemory(t *testing.T) {
	if os.Getenv("TESTCENTER_CAPTURE_SOAK_INTEGRATION") != "1" {
		t.Skip("explicit bounded 60s synthetic proxy soak only")
	}
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	k6, err := exec.LookPath("k6")
	if err != nil {
		t.Fatal("existing k6 required; not installing dependencies")
	}
	payload := bytes.Repeat([]byte("s"), soakBodyBytes)
	expected := sha256.Sum256(payload)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.Write(payload)
	}))
	defer upstream.Close()
	engine := fixtureRuntime(t, store, root, s, EmptyRules())
	client := fixtureClient(t, store, s)
	engine.mu.Lock()
	worker := engine.workers[s.ID]
	engine.mu.Unlock()
	var attempts, completed atomic.Int64
	relay := httptest.NewServer(soakRelay(client, upstream.URL, payload, &attempts, &completed))
	defer relay.Close()
	config := filepath.Join(t.TempDir(), "empty-k6-config.json")
	if err = os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, k6, "run", "--config", config, "--no-usage-report", "--no-color", "--quiet", filepath.Join(root, "k6-scripts", "capture_soak_fixture.js"))
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(), "TESTCENTER_CAPTURE_SOAK_FIXTURE_URL=" + relay.URL}
	started := time.Now()
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("bounded synthetic soak failed: %v\n%s", err, output)
	}
	t.Logf("synthetic k6 soak:\n%s", output)
	if elapsed := time.Since(started); elapsed < 60*time.Second {
		t.Fatal("not a full 60 second probe", elapsed)
	}
	count := completed.Load()
	if count < 60 || count > soakRequestLimit || count != attempts.Load() {
		t.Fatal("invalid probe coverage", count, attempts.Load())
	}
	if err = engine.Stop(s.ID); err != nil {
		t.Fatal(err)
	}
	current := waitStopped(t, engine, s, 25*time.Second)
	if current.State != "stopped" || current.Warning != "" || current.FlowCount != int(count) {
		t.Fatal("incomplete soak", current.State, current.Warning, current.FlowCount, count)
	}
	var checked int
	for page := 1; checked < int(count); page++ {
		result, err := store.Flows(context.Background(), s.ID, "http", "", page)
		if err != nil || len(result.Items) == 0 {
			t.Fatal("missing persisted page", err)
		}
		for _, raw := range result.Items {
			var flow FlowSummary
			json.Unmarshal(raw, &flow)
			detail, err := store.Detail(context.Background(), s.ID, flow.ID)
			if err != nil {
				t.Fatal(err)
			}
			var value struct {
				ResponseBody BodyRef `json:"response_body"`
			}
			if json.Unmarshal(detail, &value) != nil || value.ResponseBody.SHA256 != hex.EncodeToString(expected[:]) {
				t.Fatal("persisted body reference mismatch")
			}
			preview, err := engine.ReadBodyPreview(context.Background(), s, value.ResponseBody)
			if err != nil || !preview.Truncated || len(preview.Text) != 65536 || preview.RawBytes != soakBodyBytes {
				t.Fatal("persisted body validation failed", err)
			}
			checked++
		}
	}
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer checkCancel()
	archive, err := engine.VerifyArchive(checkCtx, s, "native.mitm")
	if err != nil || archive.Records != int(count) || archive.Health != "complete" || archive.MissingBodies != 0 {
		t.Fatal("native archive mismatch", archive, err)
	}
	usage, ok := worker.cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		t.Fatal("owned process usage unavailable")
	}
	peakBytes := int64(usage.Maxrss) * 1024
	if runtime.GOOS == "darwin" {
		peakBytes = int64(usage.Maxrss)
	}
	if peakBytes <= 0 || peakBytes > 512*1024*1024 {
		t.Fatal("owned synthetic worker exceeded 512MiB test budget", peakBytes)
	}
	t.Logf("60s owned worker: %d requests, %d verified bytes, %d archived flows, peak RSS %.2fMiB; only lightweight synthetic load, not a sustained memory-pressure/true-device test", count, count*soakBodyBytes, archive.Records, float64(peakBytes)/1024/1024)
}
func TestSoakRelayGuardsTrafficAndRejectsCorruption(t *testing.T) {
	good := []byte("synthetic")
	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.Write([]byte("different")) }))
	defer upstream.Close()
	var attempts, completed atomic.Int64
	handler := soakRelay(upstream.Client(), upstream.URL, good, &attempts, &completed)
	for _, item := range []struct {
		method, path string
		status       int
	}{{"POST", "/capture-soak-fixture/probe", 400}, {"GET", "/not-fixture", 400}, {"GET", "/capture-soak-fixture/probe?url=ignored", 400}, {"GET", "/capture-soak-fixture/probe", 502}} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(item.method, item.path, nil))
		if response.Code != item.status {
			t.Fatal(response.Code, item)
		}
	}
	if calls.Load() != 1 || completed.Load() != 0 {
		t.Fatal("invalid request escaped guard", calls.Load(), completed.Load())
	}
	attempts.Store(soakRequestLimit)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/capture-soak-fixture/probe", nil))
	if response.Code != 429 || calls.Load() != 1 {
		t.Fatal("traffic budget bypassed")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	attempts.Store(0)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/capture-soak-fixture/probe", nil).WithContext(cancelled))
	if response.Code != 502 || completed.Load() != 0 {
		t.Fatal("cancelled request passed")
	}
	for _, item := range []struct {
		name   string
		status int
		body   []byte
	}{{"short", 200, []byte("short")}, {"status", 503, good}} {
		t.Run(item.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(item.status); w.Write(item.body) }))
			defer server.Close()
			var attempted, done atomic.Int64
			handler := soakRelay(server.Client(), server.URL, good, &attempted, &done)
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, httptest.NewRequest("GET", "/capture-soak-fixture/probe", nil))
			if result.Code != 502 || done.Load() != 0 {
				t.Fatal("bad upstream counted as successful", result.Code, done.Load())
			}
		})
	}
}
func TestSoakRelayConcurrentBudgetCannotOverrun(t *testing.T) {
	raw := []byte("synthetic")
	var calls, attempted, done, accepted, rejected atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.Write(raw) }))
	defer server.Close()
	attempted.Store(soakRequestLimit - 32)
	handler := soakRelay(server.Client(), server.URL, raw, &attempted, &done)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, httptest.NewRequest("GET", "/capture-soak-fixture/probe", nil))
			switch result.Code {
			case 204:
				accepted.Add(1)
			case 429:
				rejected.Add(1)
			default:
				t.Error("unexpected relay response", result.Code)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 32 || rejected.Load() != 32 || calls.Load() != 32 || done.Load() != 32 {
		t.Fatal("concurrent budget overrun", accepted.Load(), rejected.Load(), calls.Load(), done.Load())
	}
}
