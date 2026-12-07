package capture

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"
)

// A completion retry can arrive after a reclaim or another recovery. Only
// transition an active row; never resurrect deleting/terminal/missing rows.
func (s Store) CompleteSession(ctx context.Context, v Session, state, warning string, port int) error {
	if state != "stopped" && state != "failed" && state != "interrupted" {
		return ErrConflict
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", v.ID, v.OwnerID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if current != "starting" && current != "running" && current != "stopping" {
		return nil
	}
	if _, err = tx.ExecContext(ctx, "UPDATE capture_sessions SET state=?,warning=?,proxy_port=? WHERE id=? AND owner_id=?", state, warning, port, v.ID, v.OwnerID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,?)", v.ID, v.OwnerID, state); err != nil {
		return err
	}
	return tx.Commit()
}
func retryCompletion(ctx context.Context, attempt func(context.Context) error, delays []time.Duration) error {
	var last error
	for _, delay := range delays {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		last = attempt(bounded)
		cancel()
		if last == nil || errors.Is(last, ErrNotFound) || errors.Is(last, ErrConflict) {
			return last
		}
	}
	return last
}
func (r *Runtime) persistCompletion(s Session, state, warning string, port int) {
	attempt := func(ctx context.Context) error {
		if store, ok := r.Store.(interface {
			CompleteSession(context.Context, Session, string, string, int) error
		}); ok {
			return store.CompleteSession(ctx, s, state, warning, port)
		}
		return r.Store.SetState(ctx, s, state, warning, port)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err := attempt(ctx)
	cancel()
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) {
		return
	}
	// No traffic, DB error strings, paths or account identifiers in diagnostics.
	log.Printf("[CaptureCompletion] session=%s terminal state pending; retry scheduled (%T)", s.ID, err)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := retryCompletion(ctx, attempt, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("[CaptureCompletion] session=%s terminal state not confirmed after bounded retries (%T); recovery required", s.ID, err)
		}
	}()
}
