package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func debugRule(kind, phase, filter, value string) Rule {
	return Rule{ID: uuid.NewString(), Kind: kind, Enabled: true, Phase: phase, Dialect: "mitmproxy", Filter: filter, Value: value}
}
func fixtureRuntime(t *testing.T, store Store, root string, s Session, doc RuleDocument, configure ...func(*Runtime)) *Runtime {
	t.Helper()
	r := NewRuntime(root, store)
	r.DataRoot = t.TempDir()
	for _, apply := range configure {
		apply(r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := r.ValidateNativeRules(ctx, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveConfiguration(ctx, s, doc); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if r.IsActive(s.ID) {
			r.Stop(s.ID)
		}
		deadline := time.Now().Add(20 * time.Second)
		for r.IsActive(s.ID) && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		if r.IsActive(s.ID) {
			t.Error("synthetic worker still active")
		}
	})
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		current, err := store.Session(context.Background(), s.ID, s.OwnerID)
		if err == nil && current.State == "running" {
			return r
		}
		if err == nil && current.State == "failed" {
			t.Fatal("synthetic worker failed before ready")
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("worker readiness timeout")
	return nil
}
func fixtureClient(t *testing.T, store Store, s Session) *http.Client {
	t.Helper()
	current, err := store.Session(context.Background(), s.ID, s.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", current.ProxyPort))
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}
}
func waitBreakpoint(t *testing.T, r *Runtime, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		raw, err := r.Control(ctx, id, "breakpoint.list", map[string]any{})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Items []map[string]any `json:"items"`
		}
		json.Unmarshal(raw, &result)
		if len(result.Items) > 0 {
			return result.Items[0]
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("breakpoint was not observed")
	return nil
}
func commandFixture(t *testing.T, r *Runtime, id, kind string, payload any) json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result, err := r.Control(ctx, id, kind, payload)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestDebugRulesCASCloneAndNativeExecution(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Interactive)
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Received", r.Header.Get("X-Fixture"))
		w.Header().Set("X-Construct", r.Header.Get("X-Construct"))
		fmt.Fprintf(w, "%s|%s|%s", r.Method, r.URL.Path, body)
	}))
	defer upstream.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "mapped-target") }))
	defer other.Close()
	doc := EmptyRules()
	doc.Variables = map[string]string{"suffix": "runtime"}
	header := debugRule("header", "request", "~u /echo$", "{{suffix}}")
	header.Name = "X-Fixture"
	mock := debugRule("mock", "request", "~u /mock$", "local-fixture")
	mock.Status = 201
	blocked := debugRule("block", "request", "~u /blocked$", "blocked-fixture")
	blocked.Status = 403
	paused := debugRule("breakpoint", "request", "~u /paused$", "")
	paused.Timeout = 30
	paused.TimeoutAction = "resume"
	responsePause := debugRule("breakpoint", "response", "~u /response-pause$", "")
	responsePause.Timeout = 30
	responsePause.TimeoutAction = "abort"
	timeout := debugRule("breakpoint", "request", "~u /abort$", "")
	timeout.Timeout = 5
	timeout.TimeoutAction = "abort"
	doc.Rules = []Rule{header, debugRule("body", "response", "~u /echo$", "patched-{{suffix}}"), mock, blocked, debugRule("map_remote", "request", "~u /mapped$", other.URL+"/target"), paused, responsePause, timeout}
	r := fixtureRuntime(t, store, root, s, doc)
	client := fixtureClient(t, store, s)
	fetch := func(path string, wantStatus int, wantBody string) {
		t.Helper()
		response, err := client.Get(upstream.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, e := io.ReadAll(response.Body)
		response.Body.Close()
		if e != nil || response.StatusCode != wantStatus || string(raw) != wantBody {
			t.Fatalf("unexpected synthetic %s: %d %s", path, response.StatusCode, raw)
		}
		if path == "/echo" && response.Header.Get("X-Received") != "runtime" {
			t.Fatal("request header rule did not execute")
		}
	}
	fetch("/echo", 200, "patched-runtime")
	before := upstreamCalls.Load()
	fetch("/mock", 201, "local-fixture")
	fetch("/blocked", 403, "blocked-fixture")
	if upstreamCalls.Load() != before {
		t.Fatal("mock/block reached upstream")
	}
	fetch("/mapped", 200, "mapped-target")
	type completed struct {
		status int
		body   string
		err    error
	}
	result := make(chan completed, 1)
	sendAsync := func(path string) {
		go func() {
			response, err := client.Post(upstream.URL+path, "text/plain", strings.NewReader("before"))
			if err != nil {
				result <- completed{err: err}
				return
			}
			raw, e := io.ReadAll(response.Body)
			response.Body.Close()
			result <- completed{response.StatusCode, string(raw), e}
		}()
	}
	sendAsync("/paused")
	breakpoint := waitBreakpoint(t, r, s.ID)
	commandFixture(t, r, s.ID, "breakpoint.resume", map[string]any{"token": breakpoint["token"], "edit": map[string]any{"body": "edited"}})
	response := <-result
	if response.err != nil || response.body != "POST|/paused|edited" {
		t.Fatal("request breakpoint edit failed", response)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_, err := r.Control(ctx, s.ID, "breakpoint.resume", map[string]any{"token": breakpoint["token"]})
	cancel()
	if err == nil {
		t.Fatal("stale breakpoint was executed twice")
	}
	sendAsync("/response-pause")
	breakpoint = waitBreakpoint(t, r, s.ID)
	commandFixture(t, r, s.ID, "breakpoint.resume", map[string]any{"token": breakpoint["token"], "edit": map[string]any{"status": 202, "body": "response-edited"}})
	response = <-result
	if response.err != nil || response.status != 202 || response.body != "response-edited" {
		t.Fatal("response breakpoint edit failed", response)
	}
	before = upstreamCalls.Load()
	responseHTTP, abortError := client.Get(upstream.URL + "/abort")
	if responseHTTP != nil {
		responseHTTP.Body.Close()
	}
	if abortError == nil {
		t.Fatal("timed-out abort request was forwarded")
	}
	if upstreamCalls.Load() != before {
		t.Fatal("aborted breakpoint reached upstream")
	}
	page, err := store.Flows(context.Background(), s.ID, "http", "/echo", 1)
	if err != nil || len(page.Items) == 0 {
		t.Fatal("missing completed flow")
	}
	var original FlowSummary
	json.Unmarshal(page.Items[0], &original)
	replayed := commandFixture(t, r, s.ID, "request.replay", map[string]any{"flow_id": original.ID})
	var replayResult struct {
		FlowID string `json:"flow_id"`
	}
	json.Unmarshal(replayed, &replayResult)
	if replayResult.FlowID == "" || replayResult.FlowID == original.ID {
		t.Fatal("replay did not create a distinct native flow")
	}
	built := commandFixture(t, r, s.ID, "request.send", map[string]any{"method": "POST", "url": upstream.URL + "/constructed/{{suffix}}", "body": "constructor-body", "headers": []Header{{Name: "X-Construct", Value: "{{suffix}}"}}})
	var builtResult struct {
		FlowID string `json:"flow_id"`
	}
	json.Unmarshal(built, &builtResult)
	deadline := time.Now().Add(10 * time.Second)
	var builtDetail map[string]json.RawMessage
	for time.Now().Before(deadline) {
		raw, e := store.Detail(context.Background(), s.ID, builtResult.FlowID)
		if e == nil {
			json.Unmarshal(raw, &builtDetail)
			if _, ok := builtDetail["response_body"]; ok {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	var details FlowSummary
	raw, _ := json.Marshal(builtDetail)
	json.Unmarshal(raw, &details)
	if details.ResponseStatus == nil || *details.ResponseStatus != 200 || !strings.Contains(details.URL, "/constructed/runtime") {
		t.Fatalf("native request builder failed on synthetic fixture: %s", raw)
	}
	var fields []Header
	json.Unmarshal(builtDetail["response_headers"], &fields)
	found := false
	for _, field := range fields {
		if strings.EqualFold(field.Name, "X-Construct") && field.Value == "runtime" {
			found = true
		}
	}
	if !found {
		t.Fatal("constructor header environment variable was not applied")
	}
	clone := syntheticSession(t, store, Automated)
	// Existing synthetic row is intentionally not used as a clone target: Create
	// must be atomic and protect another owner.
	copied := Session{ID: uuid.NewString(), OwnerID: clone.OwnerID, Name: "foreign clone", Kind: Automated, ListenHost: "127.0.0.1", SourceSessionID: s.ID}
	if err := store.Create(context.Background(), copied); err != ErrNotFound {
		t.Fatal("cross-owner clone accepted", err)
	}
	if _, err := store.SaveRules(context.Background(), s.ID, s.OwnerID, doc); err == nil {
		t.Fatal("running session rules were mutated")
	}
}
func TestRuleRevisionCASAndClone(t *testing.T) {
	store, _ := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	ctx := context.Background()
	doc := EmptyRules()
	rule := debugRule("header", "request", "~http", "one")
	rule.Name = "X-Fixture"
	doc.Rules = []Rule{rule}
	saved, err := store.SaveRules(ctx, s.ID, s.OwnerID, doc)
	if err != nil || saved.Revision != 1 {
		t.Fatal("initial save failed", err)
	}
	if _, err := store.SaveRules(ctx, s.ID, s.OwnerID, doc); err != ErrConflict {
		t.Fatal("stale revision accepted", err)
	}
	doc = saved
	doc.Rules[0].Value = "two"
	saved, err = store.SaveRules(ctx, s.ID, s.OwnerID, doc)
	if err != nil || saved.Revision != 2 {
		t.Fatal("revision did not advance", err)
	}
	history, err := store.RuleHistory(ctx, s.ID, s.OwnerID)
	if err != nil || len(history) != 2 || history[0].Revision != 2 || history[1].Revision != 1 || history[0].RuleCount != 1 {
		t.Fatal("history summary order mismatch", err)
	}
	old, err := store.RuleVersion(ctx, s.ID, s.OwnerID, 1)
	if err != nil || old.Rules[0].Value != "one" {
		t.Fatal("history overwritten", err)
	}
	if _, err := store.RuleVersion(ctx, s.ID, "foreign-owner", 1); err != ErrNotFound {
		t.Fatal("cross-owner history accepted")
	}
	if _, err := store.RuleHistory(ctx, s.ID, "foreign-owner"); err != ErrNotFound {
		t.Fatal("cross-owner history list accepted")
	}
	if _, err := store.RuleVersion(ctx, s.ID, s.OwnerID, 999); err != ErrNotFound {
		t.Fatal("missing revision accepted")
	}
	old.Revision = saved.Revision
	restored, err := store.SaveRules(ctx, s.ID, s.OwnerID, old)
	if err != nil || restored.Revision != 3 {
		t.Fatal("restore did not append revision", err)
	}
	// Restore the latest fixture value without altering historical revision 1 or 2.
	saved.Revision = restored.Revision
	if _, err := store.SaveRules(ctx, s.ID, s.OwnerID, saved); err != nil {
		t.Fatal(err)
	}
	target := syntheticSession(t, store, Automated)
	target.SourceSessionID = s.ID
	target.OwnerID = s.OwnerID
	// Make a new atomic clone using a separately scoped random ID, then explicitly
	// register cleanup for that exact synthetic ID.
	target.ID = uuid.NewString()
	target.Name = "synthetic cloned rules"
	if err := store.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		store.DB.ExecContext(context.Background(), "DELETE FROM capture_rule_versions WHERE session_id=?", target.ID)
		store.DB.ExecContext(context.Background(), "DELETE FROM capture_audit_events WHERE session_id=?", target.ID)
		store.DB.ExecContext(context.Background(), "DELETE FROM capture_sessions WHERE id=? AND owner_id=?", target.ID, target.OwnerID)
	})
	copied, err := store.Rules(ctx, target.ID, target.OwnerID)
	if err != nil || copied.Revision != 1 || len(copied.Rules) != 1 || copied.Rules[0].Value != "two" {
		t.Fatal("clone configuration mismatch", err)
	}
}
func TestWebSocketMessageBodiesArePreserved(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		kind, body, err := conn.ReadMessage()
		if err == nil {
			conn.WriteMessage(kind, append([]byte("echo:"), body...))
		}
	}))
	defer upstream.Close()
	r := fixtureRuntime(t, store, root, s, EmptyRules())
	current, _ := store.Session(context.Background(), s.ID, s.OwnerID)
	proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", current.ProxyPort))
	dialer := websocket.Dialer{Proxy: http.ProxyURL(proxy), HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.Dial("ws"+strings.TrimPrefix(upstream.URL, "http")+"/socket", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if err = conn.WriteMessage(websocket.TextMessage, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	_, reply, err := conn.ReadMessage()
	if err != nil || string(reply) != "echo:fixture" {
		t.Fatal("websocket echo failed", err)
	}
	var messages []struct {
		ArtifactID string `json:"artifact_id"`
		FromClient bool   `json:"from_client"`
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		page, e := store.Flows(context.Background(), s.ID, "http", "", 1)
		if e == nil && len(page.Items) > 0 {
			var flow FlowSummary
			json.Unmarshal(page.Items[0], &flow)
			raw, _ := store.Detail(context.Background(), s.ID, flow.ID)
			var detail struct {
				Messages json.RawMessage `json:"messages"`
			}
			json.Unmarshal(raw, &detail)
			json.Unmarshal(detail.Messages, &messages)
			if len(messages) >= 2 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(messages) != 2 || !messages[0].FromClient || messages[1].FromClient {
		t.Fatal("protocol message directions lost")
	}
	for index, want := range []string{"fixture", "echo:fixture"} {
		raw, e := os.ReadFile(filepath.Join(r.SessionDir(s.ID), messages[index].ArtifactID+".body"))
		if e != nil || string(raw) != want {
			t.Fatal("protocol message body lost")
		}
	}
}
