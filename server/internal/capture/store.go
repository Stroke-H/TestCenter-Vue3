package capture

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("capture session not found")
var ErrConflict = errors.New("capture state conflict")
var ErrQuota = errors.New("capture quota reached")

const MaxFlows = 5000
const MaxEvents = 30000

type Session struct {
	EditedArchiveReady bool       `json:"edited_archive_ready,omitempty"`
	SourceSessionID    string     `json:"-"`
	ID                 string     `json:"id"`
	OwnerID            string     `json:"-"`
	Name               string     `json:"name"`
	State              string     `json:"state"`
	ListenHost         string     `json:"listen_host"`
	ProxyPort          int        `json:"proxy_port"`
	Kind               WorkerKind `json:"kind"`
	CreatedAt          string     `json:"created_at"`
	LastSequence       uint64     `json:"last_sequence"`
	Warning            string     `json:"warning"`
	FlowCount          int        `json:"flow_count"`
}

type Store struct{ DB *sql.DB }

// Repository keeps the worker independent from transport and makes isolated
// engine tests possible without touching a configured business database.
type Repository interface {
	Session(context.Context, string, string) (Session, error)
	Sessions(context.Context, string) ([]Session, error)
	Create(context.Context, Session) error
	SetState(context.Context, Session, string, string, int) error
	Recover(context.Context) error
	MarkReady(context.Context, Session) error
	Flows(context.Context, string, string, string, int) (FlowPage, error)
	Detail(context.Context, string, string) (json.RawMessage, error)
	Audit(context.Context, string, string, string) error
	Ingest(context.Context, Event, []byte) error
	Rules(context.Context, string, string) (RuleDocument, error)
	SaveRules(context.Context, string, string, RuleDocument) (RuleDocument, error)
	RuleHistory(context.Context, string, string) ([]RuleVersionSummary, error)
	RuleVersion(context.Context, string, string, uint64) (RuleDocument, error)
}

func (s Store) MarkReady(ctx context.Context, v Session) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE capture_sessions SET state='running' WHERE id=? AND owner_id=? AND state='starting'", v.ID, v.OwnerID)
	return err
}

// Migrate is explicit deployment work, never called by a GET or route registration.
func (s Store) Migrate(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS capture_sessions (
   id CHAR(36) PRIMARY KEY, owner_id VARCHAR(128) NOT NULL, name VARCHAR(100) NOT NULL,
   state VARCHAR(24) NOT NULL, listen_host VARCHAR(45) NOT NULL, proxy_port INT NOT NULL DEFAULT 0,
   kind VARCHAR(24) NOT NULL, created_at VARCHAR(40) NOT NULL, last_sequence BIGINT UNSIGNED NOT NULL DEFAULT 0,
   warning VARCHAR(200) NOT NULL DEFAULT '', flow_count INT NOT NULL DEFAULT 0,
   INDEX capture_owner_created(owner_id, created_at)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS capture_flows (
   session_id CHAR(36) NOT NULL, flow_id VARCHAR(128) NOT NULL, kind VARCHAR(24) NOT NULL,
   method VARCHAR(20) NOT NULL, url TEXT NOT NULL, status INT NOT NULL DEFAULT 0,
   sequence BIGINT UNSIGNED NOT NULL, summary JSON NOT NULL, detail JSON NOT NULL,
   PRIMARY KEY(session_id,flow_id), INDEX capture_order(session_id,sequence)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS capture_events (
   session_id CHAR(36) NOT NULL, sequence BIGINT UNSIGNED NOT NULL, digest CHAR(64) NOT NULL,
   PRIMARY KEY(session_id,sequence)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS capture_audit_events (
   id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY, session_id CHAR(36) NOT NULL,
   actor_id VARCHAR(128) NOT NULL, action VARCHAR(40) NOT NULL, created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
   INDEX capture_audit_session(session_id,id)
  ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}
	for _, statement := range statements {
		if _, err := s.DB.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func scanSession(scanner interface{ Scan(...any) error }) (Session, error) {
	var v Session
	err := scanner.Scan(&v.ID, &v.OwnerID, &v.Name, &v.State, &v.ListenHost, &v.ProxyPort, &v.Kind, &v.CreatedAt, &v.LastSequence, &v.Warning, &v.FlowCount)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return v, err
}

const sessionColumns = "id,owner_id,name,state,listen_host,proxy_port,kind,created_at,last_sequence,warning,flow_count"

func (s Store) Session(ctx context.Context, id, owner string) (Session, error) {
	return scanSession(s.DB.QueryRowContext(ctx, "SELECT "+sessionColumns+" FROM capture_sessions WHERE id=? AND owner_id=?", id, owner))
}
func (s Store) Sessions(ctx context.Context, owner string) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+sessionColumns+" FROM capture_sessions WHERE owner_id=? ORDER BY created_at DESC LIMIT 100", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Session{}
	for rows.Next() {
		v, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (s Store) Create(ctx context.Context, v Session) error {
	var copied *RuleDocument
	if v.SourceSessionID != "" {
		doc, err := s.Rules(ctx, v.SourceSessionID, v.OwnerID)
		if err != nil {
			return err
		}
		doc.Revision = 1
		copied = &doc
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Global manager serializes create/start. Persistent history has a hard bound,
	// rather than deleting user captures implicitly.
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_sessions WHERE owner_id=?", v.OwnerID).Scan(&n); err != nil {
		return err
	}
	if n >= 100 {
		return ErrQuota
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO capture_sessions (id,owner_id,name,state,listen_host,kind,created_at) VALUES(?,?,?,'draft',?,?,?)", v.ID, v.OwnerID, v.Name, v.ListenHost, v.Kind, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'create')", v.ID, v.OwnerID); err != nil {
		return err
	}
	if copied != nil {
		raw, _ := json.Marshal(copied)
		if _, err = tx.ExecContext(ctx, "INSERT INTO capture_rule_versions(session_id,revision,document) VALUES(?,1,?)", v.ID, raw); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s Store) SetState(ctx context.Context, v Session, state, warning string, port int) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE capture_sessions SET state=?,warning=?,proxy_port=? WHERE id=? AND owner_id=?", state, warning, port, v.ID, v.OwnerID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 { // MySQL may report zero on identical values.
		var exists int
		if err = tx.QueryRowContext(ctx, "SELECT 1 FROM capture_sessions WHERE id=? AND owner_id=?", v.ID, v.OwnerID).Scan(&exists); err != nil {
			return ErrNotFound
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,?)", v.ID, v.OwnerID, state); err != nil {
		return err
	}
	return tx.Commit()
}

// Recover only SQL states. Never signal a stale PID after a backend restart.
func (s Store) Recover(ctx context.Context) error {
	return s.recoverSessions(ctx, "")
}

// A scoped form permits isolated recovery regression without touching live owners.
func (s Store) recoverSessions(ctx context.Context, owner string) error {
	statement := "UPDATE capture_sessions SET state='interrupted',warning='后端连接中断；请创建新会话。旧代理将在控制通道超时后自行退出。' WHERE state IN ('starting','running','stopping')"
	args := []any{}
	if owner != "" {
		statement += " AND owner_id=?"
		args = append(args, owner)
	}
	_, err := s.DB.ExecContext(ctx, statement, args...)
	return err
}

type FlowPage struct {
	Items []json.RawMessage `json:"items"`
	Total int               `json:"total"`
}

func (s Store) Flows(ctx context.Context, id, kind, query string, page int) (FlowPage, error) {
	result := FlowPage{Items: []json.RawMessage{}}
	where := "session_id=?"
	args := []any{id}
	if kind != "" {
		where += " AND kind=?"
		args = append(args, kind)
	}
	if query != "" {
		where += " AND url LIKE ?"
		args = append(args, "%"+query+"%")
	}
	if err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_flows WHERE "+where, args...).Scan(&result.Total); err != nil {
		return result, err
	}
	args = append(args, (page-1)*50)
	rows, err := s.DB.QueryContext(ctx, "SELECT summary FROM capture_flows WHERE "+where+" ORDER BY sequence DESC LIMIT 50 OFFSET ?", args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw json.RawMessage
		if err := rows.Scan(&raw); err != nil {
			return result, err
		}
		// Apply at read time too: older rows need no destructive rewrite/migration.
		raw, err = projectFlowSummary(raw)
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, raw)
	}
	return result, rows.Err()
}
func (s Store) Detail(ctx context.Context, id, flow string) (json.RawMessage, error) {
	var raw json.RawMessage
	err := s.DB.QueryRowContext(ctx, "SELECT detail FROM capture_flows WHERE session_id=? AND flow_id=?", id, flow).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return raw, err
}
func (s Store) Audit(ctx context.Context, id, actor, action string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,?)", id, actor, action)
	return err
}
func (s Store) Ingest(ctx context.Context, event Event, raw []byte) error {
	if event.Kind != "flow.upsert" && event.Kind != "flow.remove" && event.Kind != "worker.state" && event.Kind != "worker.gap" && event.Kind != "worker.command" {
		return fmt.Errorf("unsupported persisted capture event")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var last uint64
	var state string
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT last_sequence,state,flow_count FROM capture_sessions WHERE id=? FOR UPDATE", event.SessionID).Scan(&last, &state, &count); err != nil {
		return err
	}
	digestBytes := sha256.Sum256(raw)
	digest := hex.EncodeToString(digestBytes[:])
	if event.Sequence <= last {
		var previous string
		if err = tx.QueryRowContext(ctx, "SELECT digest FROM capture_events WHERE session_id=? AND sequence=?", event.SessionID, event.Sequence).Scan(&previous); err != nil {
			return err
		}
		if previous != digest {
			return ErrConflict
		}
		return nil
	}
	if event.Sequence != last+1 {
		return ErrConflict
	}
	if last >= MaxEvents {
		return ErrQuota
	}
	if state != "running" && state != "starting" && state != "stopping" {
		return ErrConflict
	}
	if event.Kind == "flow.remove" {
		result, e := tx.ExecContext(ctx, "DELETE FROM capture_flows WHERE session_id=? AND flow_id=?", event.SessionID, event.FlowID)
		if e != nil {
			return e
		}
		removed, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if removed > 0 {
			if _, e = tx.ExecContext(ctx, "UPDATE capture_sessions SET flow_count=GREATEST(flow_count-1,0) WHERE id=?", event.SessionID); e != nil {
				return e
			}
		}
	}
	if event.Kind == "flow.upsert" {
		var v FlowSummary
		if err = json.Unmarshal(event.Payload, &v); err != nil {
			return err
		}
		if v.ID != event.FlowID || (v.Kind != HTTPFlow && v.Kind != TCPFlow && v.Kind != UDPFlow && v.Kind != DNSFlow && v.Kind != UnknownFlow) {
			return fmt.Errorf("invalid flow payload")
		}
		var exists int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_flows WHERE session_id=? AND flow_id=?", event.SessionID, event.FlowID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 && count >= MaxFlows {
			return ErrQuota
		}
		summary, err := projectFlowSummary(event.Payload)
		if err != nil {
			return err
		}
		status := 0
		if v.ResponseStatus != nil {
			status = *v.ResponseStatus
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO capture_flows(session_id,flow_id,kind,method,url,status,sequence,summary,detail) VALUES(?,?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE kind=VALUES(kind),method=VALUES(method),url=VALUES(url),status=VALUES(status),sequence=VALUES(sequence),summary=VALUES(summary),detail=VALUES(detail)", event.SessionID, event.FlowID, v.Kind, v.Method, v.URL, status, event.Sequence, summary, event.Payload)
		if err != nil {
			return err
		}
		if exists == 0 {
			if _, err = tx.ExecContext(ctx, "UPDATE capture_sessions SET flow_count=flow_count+1 WHERE id=?", event.SessionID); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_events(session_id,sequence,digest) VALUES(?,?,?)", event.SessionID, event.Sequence, digest); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE capture_sessions SET last_sequence=? WHERE id=?", event.Sequence, event.SessionID); err != nil {
		return err
	}
	return tx.Commit()
}
