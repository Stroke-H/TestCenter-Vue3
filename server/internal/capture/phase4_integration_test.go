package capture

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fixtureContainerConfig(t *testing.T) ContainerConfig {
	t.Helper()
	if os.Getenv("TESTCENTER_CAPTURE_CONTAINER_INTEGRATION") != "1" {
		t.Skip("explicit dedicated VM only")
	}
	c := ContainerConfig{DockerHost: CaptureDockerHost}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := c.command(ctx, "image", "inspect", "--format", "{{.Id}}", "testcenter-capture:12.3.1-20261203").Output()
	if err != nil {
		t.Fatal(err)
	}
	c.Image = strings.TrimSpace(string(raw))
	return c
}
func TestPhase4ScriptSandboxIsolation(t *testing.T) {
	c := fixtureContainerConfig(t)
	_ = c
	_, root := integrationStore(t)
	r := NewRuntime(root, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tests := []struct {
		source string
		ok     bool
	}{
		{"function onRequest(c,r){r.headers['X-Test']='ok';return r}", true},
		{"async function onRequest(c,r){return r}", true},
		{"function onRequest(c,r){return null}", true},
		{"function onRequest(){return require('fs').readFileSync('/etc/passwd')}", false},
		{"function onRequest(){return fetch('https://example.test')}", false},
		{"function onRequest(){for(;;){}}", false},
		{"function onRequest(){return new Promise(()=>{})}", false},
		{"function onRequest(){let x=[];for(;;)x.push(new Array(100000).fill('x'))}", false},
	}
	for i, test := range tests {
		raw, _ := json.Marshal(map[string]any{"phase": "request", "script": test.source, "request": map[string]any{"method": "GET", "url": "https://example.test", "headers": map[string]string{}, "body": ""}})
		_, err := r.RunScript(ctx, raw)
		if (err == nil) != test.ok {
			t.Fatalf("sandbox case %d unexpected: %v", i, err)
		}
	}
	raw, _ := c.command(ctx, "ps", "--filter", "name=tc-capture-js-", "--format", "{{.Names}}").Output()
	if len(strings.TrimSpace(string(raw))) > 0 {
		t.Fatal("sandbox container leaked")
	}
}
func TestPhase4ScriptAndNetworkSameMaster(t *testing.T) {
	c := fixtureContainerConfig(t)
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Interactive)
	t.Cleanup(func() { c.remove(s.ID) })
	var received string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("X-Fixture")
		io.WriteString(w, strings.Repeat("x", 65536))
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(u.Port())
	doc := EmptyRules()
	doc.Network = &NetworkProfile{Enabled: true, DelayMS: 120, DownloadKbps: 512, UploadKbps: 512}
	doc.Rules = []Rule{debugRule("script", "request", "~http", "function onRequest(c,r){r.headers['X-Fixture']='sandbox-ok';return r}"), debugRule("script", "response", "~http", "function onResponse(c,r,s){s.headers['X-Response']='sandbox-ok';return s}")}
	// Script body contract is 32 KiB; network fixture uses a smaller body.
	upstream.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("X-Fixture")
		io.WriteString(w, strings.Repeat("x", 30000))
	})
	engine := fixtureRuntime(t, store, root, s, doc, func(r *Runtime) { r.Container = &c; r.containerTestHostPorts = []int{port} })
	started := time.Now()
	response, err := fixtureClient(t, store, s).Get(strings.Replace(upstream.URL, "127.0.0.1", "host.lima.internal", 1) + "/synthetic")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || received != "sandbox-ok" || response.Header.Get("X-Response") != "sandbox-ok" || len(body) != 30000 {
		t.Fatalf("pipeline failed status=%d len=%d req=%s response=%s err=%v", response.StatusCode, len(body), received, response.Header.Get("X-Response"), err)
	}
	if time.Since(started) < 300*time.Millisecond {
		t.Fatal("weak network did not add observable delay")
	}
	if !engine.IsActive(s.ID) {
		t.Fatal("network shaping stopped master")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err = engine.Inspect(ctx, s, ""); err != nil {
		t.Fatal("control channel shaped or failed", err)
	}
}
func TestPhase4HARImportPreservesSourceAndIdempotency(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	r := NewRuntime(root, store)
	r.DataRoot = t.TempDir()
	token := uuid.NewString()
	input := `{"log":{"version":"1.2","creator":{"name":"synthetic","version":"1"},"entries":[{"request":{"method":"POST","url":"https://example.test/import","headers":[{"name":"X-Test","value":"one"},{"name":"X-Test","value":"two"}],"postData":{"text":"hello","mimeType":"text/plain"}},"response":{"status":201,"headers":[],"content":{"text":"d29ybGQ=","encoding":"base64"}},"startedDateTime":"2026-12-03T10:00:00Z","_custom":{"preserve":true}}]}}`
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	imported, err := r.ImportHAR(ctx, s.OwnerID, token, "synthetic HAR", strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []string{"capture_flows", "capture_audit_events", "capture_sessions"} {
			column := "session_id"
			if table == "capture_sessions" {
				column = "id"
			}
			_, e := store.DB.ExecContext(context.Background(), "DELETE FROM "+table+" WHERE "+column+"=?", imported.ID)
			if e != nil {
				t.Error(e)
			}
		}
	})
	again, err := r.ImportHAR(ctx, s.OwnerID, token, "synthetic HAR", strings.NewReader(input))
	if err != nil || again.ID != imported.ID {
		t.Fatal("idempotent HAR import failed", err)
	}
	if _, err = r.ImportHAR(ctx, s.OwnerID, token, "synthetic HAR", strings.NewReader(strings.Replace(input, "hello", "other", 1))); err != ErrConflict {
		t.Fatal("conflicting input accepted", err)
	}
	if _, err = store.Session(ctx, imported.ID, "not-owner"); err != ErrNotFound {
		t.Fatal("cross-owner HAR visible")
	}
	page, err := store.Flows(ctx, imported.ID, "http", "", 1)
	if err != nil || page.Total != 1 {
		t.Fatal("missing imported flow", err)
	}
	original, err := r.ExportHAR(ctx, imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(original)
	if err != nil || string(data) != input {
		t.Fatal("original HAR not exact")
	}
	info, err := os.Stat(filepath.Join(r.SessionDir(imported.ID), "native.mitm"))
	if err != nil || info.Size() == 0 {
		t.Fatal("derived native missing")
	}
	var flow FlowSummary
	json.Unmarshal(page.Items[0], &flow)
	detail, err := store.Detail(ctx, imported.ID, flow.ID)
	var parsed struct {
		RequestBody  BodyRef `json:"request_body"`
		ResponseBody BodyRef `json:"response_body"`
	}
	if err != nil || json.Unmarshal(detail, &parsed) != nil || parsed.RequestBody.RecordedBytes != 5 || parsed.ResponseBody.RecordedBytes != 5 || !strings.Contains(string(detail), "wire_bytes_not_guaranteed") {
		t.Fatal("body or provenance missing", err)
	}
}
func TestNetworkProfileValidationAndScoping(t *testing.T) {
	for _, p := range []*NetworkProfile{{Enabled: true}, {Enabled: true, DelayMS: 1001}, {Enabled: true, DelayMS: 10, JitterMS: 11}, {Enabled: true, LossPercent: 31}, {Enabled: true, UploadKbps: 63}} {
		if validateNetwork(p) == nil {
			t.Fatal("invalid network profile accepted")
		}
	}
	p := NetworkProfile{Enabled: true, DelayMS: 100, JitterMS: 10, LossPercent: 3, UploadKbps: 512, DownloadKbps: 1024}
	if err := validateNetwork(&p); err != nil {
		t.Fatal(err)
	}
	value := networkBatch("vethfixture", p, p.DownloadKbps, true, 34567)
	for _, part := range []string{"dev vethfixture", "loss 3%", "rate 1024kbit", "match ip dport 18080", "match ip sport 34567"} {
		if !strings.Contains(value, part) {
			t.Fatal("missing scoping/filter", part)
		}
	}
	if strings.Contains(value, "eth0") {
		t.Fatal("host default interface touched")
	}
}

func TestPhase4WeakNetworkRateLossAndCleanup(t *testing.T) {
	c := fixtureContainerConfig(t)
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Interactive)
	t.Cleanup(func() { c.remove(s.ID) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, strings.Repeat("x", 65536))
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(u.Port())
	doc := EmptyRules()
	doc.Network = &NetworkProfile{Enabled: true, DelayMS: 40, LossPercent: 5, UploadKbps: 512, DownloadKbps: 512}
	engine := fixtureRuntime(t, store, root, s, doc, func(r *Runtime) { r.Container = &c; r.containerTestHostPorts = []int{port} })
	client := fixtureClient(t, store, s)
	started := time.Now()
	response, err := client.Post(strings.Replace(upstream.URL, "127.0.0.1", "host.lima.internal", 1)+"/rate", "text/plain", strings.NewReader(strings.Repeat("x", 65536)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(response.Body)
	response.Body.Close()
	elapsed := time.Since(started)
	if err != nil || len(raw) != 65536 || elapsed < 1500*time.Millisecond {
		t.Fatal("bidirectional rate not observed", len(raw), elapsed, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pidRaw, err := c.command(ctx, "inspect", "--format", "{{.State.Pid}}", captureContainerName(s.ID)).Output()
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(pidRaw))
	// Synthetic UDP to this session's own VM gateway port9; no external service.
	gateway, err := c.command(ctx, "network", "inspect", "--format", "{{(index .IPAM.Config 0).Gateway}}", captureContainerName(s.ID)).Output()
	if err != nil {
		t.Fatal(err)
	}
	target := strings.TrimSpace(string(gateway))
	sender := "import socket; s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); [s.sendto(b'x'*64,(" + strconv.Quote(target) + ",9)) for _ in range(180)]"
	if err = c.command(ctx, "exec", captureContainerName(s.ID), "python", "-c", sender).Run(); err != nil {
		t.Fatal(err)
	}
	stats, err := c.guest(ctx, "nsenter", "-t", pid, "-n", "tc", "-s", "-j", "qdisc", "show", "dev", "eth0").Output()
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(stats, &items) != nil {
		t.Fatal("tc stats invalid")
	}
	observed := false
	for _, item := range items {
		var kind string
		var dropped uint64
		json.Unmarshal(item["kind"], &kind)
		json.Unmarshal(item["drops"], &dropped)
		if kind == "netem" && dropped > 0 {
			observed = true
		}
	}
	if !observed {
		t.Fatal("real netem drops were not observed")
	}
	t.Logf("synthetic 64KiB upload+download duration=%s; netem drop counter positive", elapsed)
	if _, err = engine.Inspect(ctx, s, ""); err != nil {
		t.Fatal("control channel unavailable", err)
	}
	engine.Stop(s.ID)
	deadline := time.Now().Add(15 * time.Second)
	for engine.IsActive(s.ID) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if engine.IsActive(s.ID) {
		t.Fatal("session did not stop")
	}
	if c.command(ctx, "network", "inspect", captureContainerName(s.ID)).Run() == nil {
		t.Fatal("session network leaked")
	}
}
