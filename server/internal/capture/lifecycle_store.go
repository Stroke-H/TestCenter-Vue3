package capture

import "context"

func (s Store) StorageCounts(ctx context.Context, v Session) (StorageUsage, error) {
	var value StorageUsage
	if _, err := s.Session(ctx, v.ID, v.OwnerID); err != nil {
		return value, err
	}
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM capture_flows WHERE session_id=?),(SELECT COUNT(*) FROM capture_events WHERE session_id=?),(SELECT COUNT(*) FROM capture_rule_versions WHERE session_id=?)`, v.ID, v.ID, v.ID).Scan(&value.Flows, &value.Events, &value.RuleVersions)
	return value, err
}
func (s Store) BeginReclaim(ctx context.Context, v Session) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", v.ID, v.OwnerID).Scan(&state); err != nil {
		return err
	}
	if !reclaimable(state) {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE capture_sessions SET state='deleting',warning='回收未完成时可重试；其他操作已停用' WHERE id=? AND owner_id=?", v.ID, v.OwnerID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'reclaim.request')", v.ID, v.OwnerID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s Store) FinishReclaim(ctx context.Context, v Session) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", v.ID, v.OwnerID).Scan(&state); err != nil {
		return err
	}
	if state != "deleting" {
		return ErrConflict
	}
	for _, table := range []string{"capture_flows", "capture_events", "capture_rule_versions"} {
		if _, err = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE session_id=?", v.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'reclaim.complete')", v.ID, v.OwnerID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM capture_sessions WHERE id=? AND owner_id=? AND state='deleting'", v.ID, v.OwnerID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) DeleteDraft(ctx context.Context, v Session) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", v.ID, v.OwnerID).Scan(&state); err != nil {
		return err
	}
	if state != "draft" {
		return ErrConflict
	}
	for _, table := range []string{"capture_flows", "capture_events", "capture_rule_versions"} {
		if _, err = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE session_id=?", v.ID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'delete.draft')", v.ID, v.OwnerID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM capture_sessions WHERE id=? AND owner_id=? AND state='draft'", v.ID, v.OwnerID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) PrepareRestart(ctx context.Context, v Session) (Session, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", v.ID, v.OwnerID).Scan(&state); err != nil {
		return Session{}, err
	}
	if state != "stopped" && state != "failed" && state != "interrupted" {
		return Session{}, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE capture_sessions SET state='draft',warning='' WHERE id=? AND owner_id=?", v.ID, v.OwnerID); err != nil {
		return Session{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'restart')", v.ID, v.OwnerID); err != nil {
		return Session{}, err
	}
	if err = tx.Commit(); err != nil {
		return Session{}, err
	}
	return s.Session(ctx, v.ID, v.OwnerID)
}
