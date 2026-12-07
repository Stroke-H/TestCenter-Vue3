package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func importedCapacityFixture(t *testing.T, store Store, n int) (Session, []json.RawMessage) {
	t.Helper()
	s := Session{ID: uuid.NewString(), OwnerID: "capture-test-" + uuid.NewString(), Name: "synthetic capacity fixture", Kind: Automated, State: "stopped", ListenHost: "127.0.0.1", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, table := range []string{"capture_flows", "capture_events", "capture_rule_versions", "capture_audit_events"} {
			if _, err := store.DB.ExecContext(ctx, "DELETE FROM "+table+" WHERE session_id=?", s.ID); err != nil {
				t.Error("fixture cleanup", err)
			}
		}
		if _, err := store.DB.ExecContext(ctx, "DELETE FROM capture_sessions WHERE id=? AND owner_id=?", s.ID, s.OwnerID); err != nil {
			t.Error(err)
		}
	})
	details := make([]json.RawMessage, n)
	for i := range details {
		raw, err := json.Marshal(map[string]any{"id": uuid.NewString(), "kind": "http", "method": "GET", "url": fmt.Sprintf("https://example.test/synthetic/%05d", i), "has_websocket": false, "response_status": 200, "request_headers": []Header{{Name: "Authorization", Value: "SYNTHETIC_PRIVATE_DETAIL"}}, "extensions": map[string]string{"future": "SYNTHETIC_PRIVATE_DETAIL"}})
		if err != nil {
			t.Fatal(err)
		}
		details[i] = raw
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := store.ImportHARSession(ctx, s, details); err != nil {
		t.Fatal(err)
	}
	return s, details
}
func TestCapacity5000PagingK6AndFlowQuota(t *testing.T) {
	store, root := integrationStore(t)
	ctx := context.Background()
	if os.Getenv("TESTCENTER_CAPTURE_LOAD_INTEGRATION") != "1" {
		t.Skip("explicit bounded SQL/K6 synthetic load only")
	}
	k6, err := exec.LookPath("k6")
	if err != nil {
		t.Fatal("existing k6 is required; do not install implicitly")
	}
	started := time.Now()
	s, details := importedCapacityFixture(t, store, MaxFlows)
	other, _ := importedCapacityFixture(t, store, 3)
	seen := map[string]bool{}
	for page := 1; page <= MaxFlows/50; page++ {
		result, err := store.Flows(ctx, s.ID, "", "", page)
		if err != nil || result.Total != MaxFlows || len(result.Items) != 50 {
			t.Fatal("capacity page", page, err)
		}
		for _, raw := range result.Items {
			var v FlowSummary
			if json.Unmarshal(raw, &v) != nil || seen[v.ID] || strings.Contains(string(raw), "SYNTHETIC_PRIVATE_DETAIL") {
				t.Fatal("duplicate or leaked page")
			}
			seen[v.ID] = true
		}
	}
	if len(seen) != MaxFlows {
		t.Fatal("paging coverage lost")
	}
	var first FlowSummary
	json.Unmarshal(details[0], &first)
	// Emulate an old stored summary; projection must bound reads without rewriting history.
	if _, err = store.DB.ExecContext(ctx, "UPDATE capture_flows SET summary=? WHERE session_id=? AND flow_id=?", details[0], s.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	result, err := store.Flows(ctx, s.ID, "", "synthetic/00000", 1)
	if err != nil || len(result.Items) != 1 || strings.Contains(string(result.Items[0]), "SYNTHETIC_PRIVATE_DETAIL") {
		t.Fatal("legacy summary leaked", err)
	}
	detail, err := store.Detail(ctx, s.ID, first.ID)
	if err != nil || !strings.Contains(string(detail), "SYNTHETIC_PRIVATE_DETAIL") {
		t.Fatal("full detail lost", err)
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		id := strings.TrimPrefix(req.URL.Path, "/fixture/")
		owner := req.Header.Get("X-Fixture-Owner")
		if !strings.HasPrefix(req.URL.Path, "/fixture/") || (id != s.ID && id != other.ID) {
			w.WriteHeader(404)
			return
		}
		queryCtx, cancel := context.WithTimeout(req.Context(), 4*time.Second)
		defer cancel()
		if _, err := store.Session(queryCtx, id, owner); err != nil {
			w.WriteHeader(404)
			return
		}
		page, _ := strconv.Atoi(req.URL.Query().Get("page"))
		if page == 0 {
			page = 1
		}
		if page < 1 || page > 100 {
			w.WriteHeader(400)
			return
		}
		value, err := store.Flows(queryCtx, id, "", "", page)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(value)
	}))
	defer fixture.Close()
	config := filepath.Join(t.TempDir(), "k6-empty-config.json")
	if err = os.WriteFile(config, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	ids, _ := json.Marshal([]map[string]any{{"id": s.ID, "owner": s.OwnerID, "total": MaxFlows}, {"id": other.ID, "owner": other.OwnerID, "total": 3}})
	loadCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	command := exec.CommandContext(loadCtx, k6, "run", "--config", config, "--no-usage-report", "--no-color", "--quiet", filepath.Join(root, "k6-scripts", "capture_paging_fixture.js"))
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(), "TESTCENTER_CAPTURE_FIXTURE_URL=" + fixture.URL, "TESTCENTER_CAPTURE_FIXTURE_SESSIONS=" + string(ids)}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("synthetic k6 failed: %v\n%s", err, output)
	}
	t.Logf("bounded synthetic k6:\n%s", output)
	if err = store.SetState(ctx, s, "running", "", 0); err != nil {
		t.Fatal(err)
	}
	existing := Event{Version: 1, SessionID: s.ID, Sequence: 1, Kind: "flow.upsert", FlowID: first.ID, Payload: details[0]}
	raw, _ := json.Marshal(existing)
	if err = store.Ingest(ctx, existing, raw); err != nil {
		t.Fatal("existing flow update rejected at capacity", err)
	}
	next := existing
	next.Sequence = 2
	next.FlowID = uuid.NewString()
	next.Payload, _ = json.Marshal(FlowSummary{ID: next.FlowID, Kind: HTTPFlow, URL: "https://example.test/overflow"})
	raw, _ = json.Marshal(next)
	if err = store.Ingest(ctx, next, raw); !errors.Is(err, ErrQuota) {
		t.Fatal("5001st flow accepted", err)
	}
	current, err := store.Session(ctx, s.ID, s.OwnerID)
	if err != nil || current.LastSequence != 1 || current.FlowCount != MaxFlows {
		t.Fatal("quota changed state", err)
	}
	t.Logf("5000 real SQL rows, 100 complete pages, bounded k6, quota rejection verified in %s", time.Since(started).Round(time.Millisecond))
}
func TestConcurrentDurableAckAndRollback(t *testing.T) {
	store, _ := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	ctx := context.Background()
	if err := store.SetState(ctx, s, "running", "", 0); err != nil {
		t.Fatal(err)
	}
	event := Event{Version: 1, SessionID: s.ID, Sequence: 1, Kind: "flow.upsert", FlowID: "same", Payload: json.RawMessage(`{"id":"same","kind":"http","url":"https://example.test/same"}`)}
	raw, _ := json.Marshal(event)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := store.Ingest(ctx, event, raw); err != nil {
				t.Error("duplicate delivery rejected", err)
			}
		}()
	}
	wg.Wait()
	value, err := store.Session(ctx, s.ID, s.OwnerID)
	if err != nil || value.LastSequence != 1 || value.FlowCount != 1 {
		t.Fatal(value, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	event.Sequence = 2
	raw, _ = json.Marshal(event)
	if err = store.Ingest(cancelled, event, raw); err == nil {
		t.Fatal("cancelled transaction committed")
	}
	value, err = store.Session(ctx, s.ID, s.OwnerID)
	if err != nil || value.LastSequence != 1 {
		t.Fatal("rollback changed sequence", err)
	}
	// Seed only this synthetic cursor to test the event budget without 30000 writes.
	if _, err = store.DB.ExecContext(ctx, "UPDATE capture_sessions SET last_sequence=? WHERE id=? AND owner_id=?", MaxEvents, s.ID, s.OwnerID); err != nil {
		t.Fatal(err)
	}
	event.Sequence = MaxEvents + 1
	raw, _ = json.Marshal(event)
	if err = store.Ingest(ctx, event, raw); !errors.Is(err, ErrQuota) {
		t.Fatal("event budget exceeded", err)
	}
}
