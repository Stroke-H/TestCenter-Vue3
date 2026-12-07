package capture

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorageWalkRejectsUnsafeEntries(t *testing.T) {
	r := NewRuntime("", nil)
	r.DataRoot = t.TempDir()
	id := uuid.NewString()
	if err := os.MkdirAll(r.SessionDir(id), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.SessionDir(id), "body"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	value, err := r.sessionUsage(context.Background(), id)
	if err != nil || value.HostBytes != 7 || value.HostFiles != 1 {
		t.Fatal(value, err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(r.SessionDir(id), "link")); err != nil {
		t.Fatal(err)
	}
	if _, err = r.sessionUsage(context.Background(), id); err == nil {
		t.Fatal("followed symbolic link")
	}
	if _, err = r.sessionUsage(context.Background(), "../outside"); err == nil {
		t.Fatal("accepted traversal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = r.sessionUsage(ctx, id); err == nil {
		t.Fatal("ignored cancellation")
	}
}
func TestReclaimStates(t *testing.T) {
	for _, state := range []string{"draft", "starting", "running", "stopping", "unknown"} {
		if reclaimable(state) {
			t.Fatal(state)
		}
	}
	for _, state := range []string{"stopped", "failed", "interrupted", "deleting"} {
		if !reclaimable(state) {
			t.Fatal(state)
		}
	}
}
func TestCaptureLifecycleSyntheticReclaim(t *testing.T) {
	store, root := integrationStore(t)
	if os.Getenv("TESTCENTER_CAPTURE_CONTAINER_INTEGRATION") != "1" {
		t.Skip("dedicated VM synthetic resources only")
	}
	s := syntheticSession(t, store, Automated)
	other := syntheticSession(t, store, Automated)
	ctx := context.Background()
	r := NewRuntime(root, store)
	r.DataRoot = t.TempDir()
	// Only generated test UUIDs; never address an existing capture history.
	if err := store.SetState(ctx, s, "stopped", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.SessionDir(s.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.SessionDir(s.ID), "fixture"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	config := ContainerConfig{DockerHost: CaptureDockerHost}
	if err := config.command(ctx, "volume", "create", captureVolumeName(s.ID)).Run(); err != nil {
		t.Fatal("synthetic VM volume unavailable")
	}
	t.Cleanup(func() { _ = config.command(context.Background(), "volume", "rm", captureVolumeName(s.ID)).Run() })
	loaded, err := LoadContainerConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	config.Image = loaded.Image
	if err = config.command(ctx, "container", "create", "--name", captureContainerName(s.ID), "--label", "testcenter.capture.session="+s.ID, "--network", "none", "--mount", "type=volume,source="+captureVolumeName(s.ID)+",target=/capture", config.Image, "--version").Run(); err != nil {
		t.Fatal("synthetic stopped container unavailable")
	}
	t.Cleanup(func() { _ = config.command(context.Background(), "container", "rm", captureContainerName(s.ID)).Run() })
	if err := r.Reclaim(ctx, Session{ID: s.ID, OwnerID: other.OwnerID}); err == nil {
		t.Fatal("cross-owner reclaimed")
	}
	if err := r.Reclaim(ctx, other); err == nil {
		t.Fatal("draft reclaimed")
	}
	// Simulate backend exit between request and resource removal. Persisted
	// state must be retriable without touching anyone else's session.
	if err := store.BeginReclaim(ctx, s); err != nil {
		t.Fatal(err)
	}
	usage, err := r.StorageUsage(ctx, s)
	if err != nil || usage.HostBytes != 9 || usage.VolumeState != "measured" {
		t.Fatal(usage, err)
	}
	if err = r.Reclaim(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Session(ctx, s.ID, s.OwnerID); err != ErrNotFound {
		t.Fatal("row retained", err)
	}
	if _, err = os.Lstat(r.SessionDir(s.ID)); !os.IsNotExist(err) {
		t.Fatal("directory retained", err)
	}
	if exists, e := config.resourceExists(ctx, "volume", captureVolumeName(s.ID)); e != nil || exists {
		t.Fatal("volume retained", e)
	}
	var audit int
	if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_audit_events WHERE session_id=? AND action='reclaim.complete'", s.ID).Scan(&audit); err != nil || audit != 1 {
		t.Fatal("audit not retained", audit, err)
	}
	if _, err = store.Session(ctx, other.ID, other.OwnerID); err != nil {
		t.Fatal("another session affected", err)
	}
}
func TestArchiveVerificationSyntheticHAR(t *testing.T) {
	store, root := integrationStore(t)
	r := NewRuntime(root, store)
	r.DataRoot = t.TempDir()
	owner := "capture-test-" + uuid.NewString()
	raw := `{"log":{"version":"1.2","entries":[{"startedDateTime":"2026-12-03T00:00:00Z","time":1,"request":{"method":"POST","url":"https://example.test/private?token=SECRET","headers":[{"name":"Authorization","value":"SECRET"}],"queryString":[],"postData":{"mimeType":"application/json","text":"{\"value\":\"SECRET\"}"},"bodySize":18,"httpVersion":"HTTP/1.1"},"response":{"status":200,"statusText":"OK","headers":[],"content":{"size":2,"mimeType":"application/json","text":"{}"},"httpVersion":"HTTP/1.1"},"cache":{},"timings":{"send":0,"wait":1,"receive":0}}]}}`
	s, err := r.ImportHAR(context.Background(), owner, uuid.NewString(), "synthetic archive check", strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []string{"capture_flows", "capture_events", "capture_rule_versions", "capture_audit_events"} {
			_, _ = store.DB.Exec("DELETE FROM "+table+" WHERE session_id=?", s.ID)
		}
		_, _ = store.DB.Exec("DELETE FROM capture_sessions WHERE id=? AND owner_id=?", s.ID, owner)
	})
	result, err := r.VerifyArchive(context.Background(), s, "native.mitm")
	if err != nil || result.Records != 1 || len(result.SHA256) != 64 || result.Health != "unknown" {
		t.Fatal(result, err)
	}
	manifest, _ := json.Marshal(result)
	if strings.Contains(string(manifest), "SECRET") || strings.Contains(string(manifest), "example.test") {
		t.Fatal("traffic leaked into integrity manifest")
	}
	file, err := os.OpenFile(filepath.Join(r.SessionDir(s.ID), "native.mitm"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString("100:truncated")
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.VerifyArchive(context.Background(), s, "native.mitm"); err == nil {
		t.Fatal("truncated archive passed")
	}
}

type draftDeleteMock struct {
	Repository
	session Session
	deleted bool
}

func (m *draftDeleteMock) Session(_ context.Context, id, owner string) (Session, error) {
	if id != m.session.ID || owner != m.session.OwnerID {
		return Session{}, ErrNotFound
	}
	return m.session, nil
}
func (m *draftDeleteMock) DeleteDraft(_ context.Context, v Session) error {
	if v.State != "draft" {
		return ErrConflict
	}
	m.deleted = true
	return nil
}
func (m *draftDeleteMock) PrepareRestart(_ context.Context, v Session) (Session, error) {
	return v, nil
}

func TestDeleteAllowsDraftWhileReclaimRejectsDraft(t *testing.T) {
	s := Session{ID: uuid.NewString(), OwnerID: "synthetic-owner", State: "draft", Kind: Automated, ListenHost: "127.0.0.1"}
	mock := &draftDeleteMock{session: s}
	r := NewRuntime("", mock)
	r.DataRoot = t.TempDir()
	if err := os.MkdirAll(r.SessionDir(s.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(context.Background(), s); err != nil {
		t.Fatal("draft delete failed:", err)
	}
	if !mock.deleted {
		t.Fatal("expected DeleteDraft to be called")
	}
	if _, err := os.Stat(r.SessionDir(s.ID)); !os.IsNotExist(err) {
		t.Fatal("expected session dir removed")
	}
}

func TestRestartRejectsNonTerminalStates(t *testing.T) {
	for _, state := range []string{"draft", "starting", "running", "stopping", "deleting"} {
		s := Session{ID: uuid.NewString(), OwnerID: "synthetic-owner", State: state, Kind: Automated, ListenHost: "127.0.0.1"}
		mock := &draftDeleteMock{session: s}
		r := NewRuntime("", mock)
		if err := r.Restart(context.Background(), s); err != ErrConflict {
			t.Fatalf("expected ErrConflict for state %q, got %v", state, err)
		}
	}
}
