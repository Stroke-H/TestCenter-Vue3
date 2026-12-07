package capture

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCompletionRetryRecoversAndIsBounded(t *testing.T) {
	calls := 0
	err := retryCompletion(context.Background(), func(ctx context.Context) error {
		calls++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("attempt has no deadline")
		}
		if calls < 3 {
			return errors.New("synthetic unavailable")
		}
		return nil
	}, []time.Duration{0, 0, 0, 0})
	if err != nil || calls != 3 {
		t.Fatal(calls, err)
	}
	calls = 0
	err = retryCompletion(context.Background(), func(context.Context) error { calls++; return errors.New("synthetic permanent outage") }, []time.Duration{0, 0})
	if err == nil || calls != 2 {
		t.Fatal("unbounded retry", calls, err)
	}
}
func TestCompletionRetryCancellationAndDeletedSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	if err := retryCompletion(ctx, func(context.Context) error { called = true; return nil }, []time.Duration{time.Hour}); !errors.Is(err, context.Canceled) || called {
		t.Fatal(err, called)
	}
	calls := 0
	err := retryCompletion(context.Background(), func(context.Context) error { calls++; return ErrNotFound }, []time.Duration{0, 0})
	if err != ErrNotFound || calls != 1 {
		t.Fatal(calls, err)
	}
}
func TestCompletionSQLCannotResurrectReclaimOrDuplicateAudit(t *testing.T) {
	store, _ := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	ctx := context.Background()
	if err := store.SetState(ctx, s, "running", "", 12345); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteSession(ctx, s, "stopped", "synthetic complete", 12345); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteSession(ctx, s, "failed", "late failure", 12345); err != nil {
		t.Fatal(err)
	}
	current, err := store.Session(ctx, s.ID, s.OwnerID)
	if err != nil || current.State != "stopped" || current.Warning != "synthetic complete" {
		t.Fatal(current, err)
	}
	var audits int
	if err = store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_audit_events WHERE session_id=? AND action='stopped'", s.ID).Scan(&audits); err != nil || audits != 1 {
		t.Fatal("duplicate completion audit", audits, err)
	}
	if err = store.BeginReclaim(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err = store.CompleteSession(ctx, s, "stopped", "late retry", 0); err != nil {
		t.Fatal(err)
	}
	current, err = store.Session(ctx, s.ID, s.OwnerID)
	if err != nil || current.State != "deleting" {
		t.Fatal("resurrected reclaim", current, err)
	}
	other := s
	other.OwnerID = "not-owner"
	if err = store.CompleteSession(ctx, other, "stopped", "", 0); err != ErrNotFound {
		t.Fatal("cross-owner completion", err)
	}
}
