package capture

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testcenter-server/database"
	"testing"
	"time"
)

func integrationStore(t *testing.T) (Store, string) {
	t.Helper()
	if os.Getenv("TESTCENTER_CAPTURE_INTEGRATION") != "1" {
		t.Skip("explicit synthetic capture integration only")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TESTCENTER_DB_CONFIG_FILE", filepath.Join(root, "server", "data", "database_config.json"))
	manager := database.NewManager()
	t.Cleanup(func() { manager.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, _, err := manager.DB(ctx)
	if err != nil {
		t.Fatal("integration database unavailable")
	}
	return Store{DB: db}, root
}
func syntheticSession(t *testing.T, store Store, kind WorkerKind) Session {
	t.Helper()
	s := Session{ID: uuid.NewString(), OwnerID: "capture-test-" + uuid.NewString(), Name: "synthetic integration fixture", State: "draft", Kind: kind, ListenHost: "127.0.0.1"}
	if err := store.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, table := range []string{"capture_rule_versions", "capture_events", "capture_flows", "capture_audit_events"} {
			if _, err := store.DB.ExecContext(ctx, "DELETE FROM "+table+" WHERE session_id=?", s.ID); err != nil {
				t.Error("synthetic capture cleanup failed")
			}
		}
		if _, err := store.DB.ExecContext(ctx, "DELETE FROM capture_sessions WHERE id=? AND owner_id=?", s.ID, s.OwnerID); err != nil {
			t.Error("synthetic session cleanup failed")
		}
	})
	return s
}
func TestCaptureStoreIdempotencyAndOwnership(t *testing.T) {
	store, _ := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	ctx := context.Background()
	if _, err := store.Session(ctx, s.ID, "not-the-owner"); err != ErrNotFound {
		t.Fatal("cross-owner session lookup was accepted")
	}
	if err := store.SetState(ctx, s, "running", "", 18080); err != nil {
		t.Fatal(err)
	}
	event := Event{Version: 1, SessionID: s.ID, Sequence: 1, Kind: "flow.upsert", FlowID: "fixture", Payload: json.RawMessage(`{"id":"fixture","kind":"http","method":"GET","url":"http://example.test/synthetic","request_headers":[{"name":"x-test","value":"one"},{"name":"x-test","value":"two"}]}`)}
	raw, _ := json.Marshal(event)
	if err := store.Ingest(ctx, event, raw); err != nil {
		t.Fatal(err)
	}
	if err := store.Ingest(ctx, event, raw); err != nil {
		t.Fatal("idempotent event rejected", err)
	}
	page, err := store.Flows(ctx, s.ID, "", "", 1)
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatal("unexpected flow page", err)
	}
	if strings.Contains(string(page.Items[0]), "request_headers") {
		t.Fatal("list leaks lazy detail")
	}
	detail, err := store.Detail(ctx, s.ID, "fixture")
	if err != nil || !strings.Contains(string(detail), "request_headers") {
		t.Fatal("detail lost repeated headers")
	}
	event.Payload = json.RawMessage(`{"id":"fixture","kind":"http","method":"POST","url":"http://example.test/changed"}`)
	changed, _ := json.Marshal(event)
	if err := store.Ingest(ctx, event, changed); err != ErrConflict {
		t.Fatal("conflicting duplicate accepted", err)
	}
	event.Sequence = 3
	changed, _ = json.Marshal(event)
	if err := store.Ingest(ctx, event, changed); err != ErrConflict {
		t.Fatal("sequence gap accepted", err)
	}
}
func TestPinnedEngineHTTPAndTLSRoundTrip(t *testing.T) {
	store, root := integrationStore(t)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Capture-Fixture", "one")
		w.Header().Add("X-Capture-Fixture", "two")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"synthetic":"capture-fixture"}`)
	})
	upstream := httptest.NewServer(handler)
	defer upstream.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	for _, kind := range []WorkerKind{Interactive, Automated} {
		t.Run(string(kind), func(t *testing.T) {
			s := syntheticSession(t, store, kind)
			engine := NewRuntime(root, store)
			engine.DataRoot = t.TempDir()
			trusted := filepath.Join(t.TempDir(), "upstream.pem")
			if err := os.WriteFile(trusted, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: secure.Certificate().Raw}), 0600); err != nil {
				t.Fatal(err)
			}
			engine.TrustedUpstreamCA = trusted
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := engine.Start(ctx, s); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if engine.IsActive(s.ID) {
					engine.Stop(s.ID)
				}
				deadline := time.Now().Add(20 * time.Second)
				for engine.IsActive(s.ID) && time.Now().Before(deadline) {
					time.Sleep(100 * time.Millisecond)
				}
				if engine.IsActive(s.ID) {
					t.Error("synthetic worker did not exit")
				}
			})
			deadline := time.Now().Add(15 * time.Second)
			var current Session
			for time.Now().Before(deadline) {
				current, _ = store.Session(context.Background(), s.ID, s.OwnerID)
				if current.State == "running" {
					break
				}
				if current.State == "failed" {
					t.Fatal("synthetic worker exited before ready")
				}
				time.Sleep(100 * time.Millisecond)
			}
			if current.State != "running" {
				t.Fatal("worker readiness timeout")
			}
			ca, err := os.ReadFile(filepath.Join(engine.SessionDir(s.ID), "conf", "mitmproxy-ca-cert.pem"))
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM(ca) {
				t.Fatal("missing session CA")
			}
			proxy, _ := url.Parse("http://127.0.0.1:" + fmtPort(current.ProxyPort))
			transport := &http.Transport{Proxy: http.ProxyURL(proxy), TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 10 * time.Second}
			for _, target := range []string{upstream.URL + "/plain", secure.URL + "/secure"} {
				response, err := client.Get(target)
				if err != nil {
					t.Fatal("synthetic proxy request failed", err)
				}
				body, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil || string(body) != `{"synthetic":"capture-fixture"}` || len(response.Header.Values("X-Capture-Fixture")) != 2 {
					t.Fatal("proxy altered fixture response")
				}
			}
			deadline = time.Now().Add(10 * time.Second)
			responsesReady := false
			for time.Now().Before(deadline) {
				current, _ = store.Session(context.Background(), s.ID, s.OwnerID)
				pending, e := store.Flows(context.Background(), s.ID, "http", "", 1)
				responsesReady = e == nil && pending.Total == 2
				for _, value := range pending.Items {
					var summary FlowSummary
					json.Unmarshal(value, &summary)
					if summary.ResponseStatus == nil || *summary.ResponseStatus != 200 {
						responsesReady = false
					}
				}
				if responsesReady {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if current.FlowCount != 2 || !responsesReady {
				t.Fatal("bridge did not persist both flows")
			}
			page, err := store.Flows(context.Background(), s.ID, "http", "", 1)
			if err != nil || page.Total != 2 {
				t.Fatal("flow query mismatch", err)
			}
			for _, raw := range page.Items {
				var summary FlowSummary
				json.Unmarshal(raw, &summary)
				inspectCtx, inspectCancel := context.WithTimeout(context.Background(), 8*time.Second)
				snapshot, inspectErr := engine.Inspect(inspectCtx, s, summary.ID)
				inspectCancel()
				if inspectErr != nil {
					t.Fatal("native same-worker inspection failed", inspectErr)
				}
				var inspection struct {
					Version  string `json:"version"`
					Match    bool   `json:"rules_match"`
					Commands struct {
						Items []string `json:"items"`
					} `json:"commands"`
					Views struct {
						Items []string `json:"items"`
					} `json:"contentviews"`
					Flow struct {
						ID     string `json:"id"`
						Server struct {
							TLS  bool           `json:"tls"`
							Cert map[string]any `json:"certificate"`
						} `json:"server"`
					} `json:"flow"`
				}
				if json.Unmarshal(snapshot, &inspection) != nil || inspection.Version != EngineVersion || !inspection.Match || inspection.Flow.ID != summary.ID || len(inspection.Commands.Items) == 0 || len(inspection.Views.Items) == 0 {
					t.Fatalf("inspection mismatch: %s", snapshot)
				}
				if strings.Contains(summary.URL, "/secure") && (!inspection.Flow.Server.TLS || inspection.Flow.Server.Cert["sha256"] == nil) {
					t.Fatal("TLS metadata missing")
				}
				for _, secret := range []string{"capture-fixture", "web_password", "confdir", "private_key"} {
					if strings.Contains(string(snapshot), `"`+secret+`":`) {
						t.Fatal("sensitive option disclosed")
					}
				}
				detail, err := store.Detail(context.Background(), s.ID, summary.ID)
				if err != nil {
					t.Fatal(err)
				}
				var value map[string]json.RawMessage
				json.Unmarshal(detail, &value)
				var ref BodyRef
				json.Unmarshal(value["response_body"], &ref)
				body, err := os.ReadFile(filepath.Join(engine.SessionDir(s.ID), ref.ArtifactID+".body"))
				if err != nil || !strings.Contains(string(body), "capture-fixture") {
					t.Fatal("raw body was not retained")
				}
			}
			foreign := s
			foreign.OwnerID = "not-the-owner"
			if _, err := engine.Inspect(context.Background(), foreign, ""); err != ErrNotFound {
				t.Fatal("foreign inspector accepted", err)
			}
			if _, err := engine.Control(context.Background(), s.ID, "commands.execute", map[string]string{}); err == nil {
				t.Fatal("arbitrary native command accepted")
			}
			if err := engine.Stop(s.ID); err != nil {
				t.Fatal(err)
			}
			deadline = time.Now().Add(20 * time.Second)
			for engine.IsActive(s.ID) && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
			}
			if engine.IsActive(s.ID) {
				t.Fatal("worker stop timeout")
			}
			current, _ = store.Session(context.Background(), s.ID, s.OwnerID)
			if current.State != "stopped" || current.Warning != "" {
				t.Fatal("worker finished with an incomplete capture", current.State, current.Warning)
			}
			archive := filepath.Join(engine.SessionDir(s.ID), "native.mitm")
			command := exec.Command(filepath.Join(root, ".runtime", "capture", "bin", "python"), "-c",
				"import sys;from mitmproxy.io import FlowReader;f=list(FlowReader(open(sys.argv[1],'rb')).stream());assert len(f)==2;assert all(x.response.raw_content==b'{\"synthetic\":\"capture-fixture\"}' for x in f);print('archive verified')", archive)
			command.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1"}
			if raw, err := command.CombinedOutput(); err != nil {
				t.Fatalf("native archive verification failed: %s", raw)
			}
			exportContext, exportCancel := context.WithTimeout(context.Background(), 15*time.Second)
			exported, exportErr := engine.ExportHAR(exportContext, s.ID)
			exportCancel()
			if exportErr != nil {
				t.Fatal(exportErr)
			}
			exportBytes, err := os.ReadFile(exported)
			if err != nil {
				t.Fatal(err)
			}
			var har struct {
				Log struct {
					Entries []json.RawMessage `json:"entries"`
				} `json:"log"`
			}
			if json.Unmarshal(exportBytes, &har) != nil || len(har.Log.Entries) != 2 {
				t.Fatal("HAR export incomplete")
			}
			if err := engine.Start(context.Background(), s); err != ErrConflict {
				t.Fatal("completed session was restarted from stale request", err)
			}
		})
	}
}
func fmtPort(port int) string { return strconv.Itoa(port) }
