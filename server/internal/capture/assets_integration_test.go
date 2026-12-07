package capture

import (
	"bytes"
	"context"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedFileMockNativeBytesCloneAndIntegrity(t *testing.T) {
	store, root := integrationStore(t)
	ctx := context.Background()
	s := syntheticSession(t, store, Automated)
	dir := t.TempDir()
	uploader := NewRuntime(root, store)
	uploader.DataRoot = dir
	raw := []byte{0, 255, 1, 2, 3, 0, 128}
	asset, err := uploader.UploadAsset(ctx, s, "fixture.bin", "application/octet-stream", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uploader.UploadAsset(ctx, Session{ID: s.ID, OwnerID: "foreign"}, "bad.bin", "application/octet-stream", bytes.NewReader(raw)); err != ErrNotFound {
		t.Fatal("cross-owner upload accepted")
	}
	doc := EmptyRules()
	rule := debugRule("mock_file", "request", "~http", "")
	rule.Status = 202
	rule.Asset = &asset
	doc.Rules = []Rule{rule}
	engine := fixtureRuntime(t, store, root, s, doc, func(r *Runtime) { r.DataRoot = dir })
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("file mock contacted upstream") }))
	defer upstream.Close()
	response, err := fixtureClient(t, store, s).Get(upstream.URL + "/mock")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != 202 || !bytes.Equal(raw, data) {
		t.Fatal("binary mock bytes changed")
	}
	target := Session{ID: uuid.NewString(), OwnerID: s.OwnerID, Name: "synthetic asset clone", Kind: Automated, ListenHost: "127.0.0.1", SourceSessionID: s.ID}
	if err := engine.CloneSession(ctx, target); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []string{"capture_rule_versions", "capture_audit_events", "capture_events", "capture_flows"} {
			store.DB.ExecContext(context.Background(), "DELETE FROM "+table+" WHERE session_id=?", target.ID)
		}
		store.DB.ExecContext(context.Background(), "DELETE FROM capture_sessions WHERE id=? AND owner_id=?", target.ID, target.OwnerID)
	})
	copied, err := engine.readAsset(target.ID, &asset)
	if err != nil || !bytes.Equal(copied, raw) {
		t.Fatal("clone lost managed bytes", err)
	}
	path := filepath.Join(engine.SessionDir(target.ID), "resources", asset.ID+".mock")
	if err := os.WriteFile(path, []byte{1, 255, 1, 2, 3, 0, 128}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.readAsset(target.ID, &asset); err == nil {
		t.Fatal("corrupt asset accepted")
	}
	if err := engine.Start(ctx, target); err == nil {
		t.Fatal("corrupt asset launched proxy")
	}
}
