package capture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxHARImport = 8 * 1024 * 1024

type harImportIdentity struct {
	SHA256 string `json:"sha256"`
	Count  int    `json:"count"`
}

func (r *Runtime) ImportHAR(ctx context.Context, owner, token, name string, input io.Reader) (Session, error) {
	if !validSessionID(token) || owner == "" || utf8.RuneCountInString(strings.TrimSpace(name)) < 1 || utf8.RuneCountInString(name) > 60 {
		return Session{}, fmt.Errorf("导入编号或名称不合法")
	}
	if !r.exportMu.TryLock() {
		return Session{}, fmt.Errorf("已有导入/导出执行中，请稍后重试")
	}
	defer r.exportMu.Unlock()
	raw, err := io.ReadAll(io.LimitReader(input, MaxHARImport+1))
	if err != nil || len(raw) > MaxHARImport {
		return Session{}, fmt.Errorf("HAR最多8MiB")
	}
	hash := sha256.Sum256(raw)
	digest := hex.EncodeToString(hash[:])
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("capture-har:"+owner+":"+token)).String()
	existing, err := r.Store.Session(ctx, id, owner)
	if err == nil {
		path := filepath.Join(r.SessionDir(id), "har-identity.json")
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			return Session{}, ErrConflict
		}
		data, e := os.ReadFile(path)
		var identity harImportIdentity
		if e == nil && json.Unmarshal(data, &identity) == nil && identity.SHA256 == digest {
			return existing, nil
		}
		return Session{}, ErrConflict
	}
	if !errors.Is(err, ErrNotFound) {
		return Session{}, err
	}
	importer, ok := r.Store.(interface {
		ImportHARSession(context.Context, Session, []json.RawMessage) error
	})
	if !ok {
		return Session{}, fmt.Errorf("存储不支持HAR导入")
	}
	if err = r.checkDisk(64 * 1024 * 1024); err != nil {
		return Session{}, err
	}
	parent := filepath.Join(r.PrivateRoot(), "sessions")
	if err = privateDir(parent); err != nil {
		return Session{}, err
	}
	temp, err := os.MkdirTemp(parent, ".har-import-")
	if err != nil {
		return Session{}, err
	}
	defer os.RemoveAll(temp)
	source := filepath.Join(temp, "original.har")
	if err = os.WriteFile(source, raw, 0600); err != nil {
		return Session{}, err
	}
	command := exec.CommandContext(ctx, filepath.Join(r.Root, ".runtime", "capture", "bin", "python"), "-B", filepath.Join(r.Root, "tools", "capture", "import_har.py"), source, temp)
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1"}
	if command.Run() != nil {
		return Session{}, fmt.Errorf("HAR格式不支持、字段/正文超限或转换超时；未创建记录，请检查文件")
	}
	manifestFile, err := os.Open(filepath.Join(temp, "har-manifest.json"))
	if err != nil {
		return Session{}, err
	}
	manifest, err := io.ReadAll(io.LimitReader(manifestFile, 32*1024*1024+1))
	manifestFile.Close()
	if err != nil || len(manifest) > 32*1024*1024 {
		return Session{}, ErrQuota
	}
	var details []json.RawMessage
	if json.Unmarshal(manifest, &details) != nil || len(details) < 1 || len(details) > MaxFlows {
		return Session{}, fmt.Errorf("HAR条目不合法")
	}
	identity, _ := json.Marshal(harImportIdentity{SHA256: digest, Count: len(details)})
	if err = os.WriteFile(filepath.Join(temp, "har-identity.json"), identity, 0600); err != nil {
		return Session{}, err
	}
	target := r.SessionDir(id)
	if _, e := os.Lstat(target); e == nil {
		return Session{}, fmt.Errorf("该次导入存在待核对文件，请勿重复创建；请联系维护者核对")
	} else if !os.IsNotExist(e) {
		return Session{}, e
	}
	if err = os.Rename(temp, target); err != nil {
		return Session{}, err
	}
	session := Session{ID: id, OwnerID: owner, Name: strings.TrimSpace(name), State: "stopped", Kind: Automated, ListenHost: "127.0.0.1", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), FlowCount: len(details), Warning: "HAR导入：原文件完整保留；原生归档为派生HTTP数据，不保证原始线缆字节/协议时序。"}
	if err = importer.ImportHARSession(ctx, session, details); err != nil {
		// Commit errors can be ambiguous. Preserve files instead of deleting possibly committed user data.
		return Session{}, fmt.Errorf("HAR保存未确认；已保留本次文件，请刷新会话核对后再操作")
	}
	return session, nil
}
func (s Store) ImportHARSession(ctx context.Context, session Session, details []json.RawMessage) error {
	if len(details) < 1 || len(details) > MaxFlows || !validSessionID(session.ID) {
		return ErrQuota
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM capture_sessions WHERE owner_id=?", session.OwnerID).Scan(&count); err != nil {
		return err
	}
	if count >= 100 {
		return ErrQuota
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO capture_sessions(id,owner_id,name,state,listen_host,kind,created_at,warning,flow_count) VALUES(?,?,?,'stopped',?,?,?,?,?)", session.ID, session.OwnerID, session.Name, session.ListenHost, session.Kind, session.CreatedAt, session.Warning, len(details))
	if err != nil {
		return err
	}
	statement, err := tx.PrepareContext(ctx, "INSERT INTO capture_flows(session_id,flow_id,kind,method,url,status,sequence,summary,detail) VALUES(?,?,'http',?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer statement.Close()
	for index, raw := range details {
		var flow FlowSummary
		if len(raw) > MaxEventBytes || json.Unmarshal(raw, &flow) != nil || !validSessionID(flow.ID) || flow.Kind != HTTPFlow {
			return ErrConflict
		}
		summary, summaryErr := projectFlowSummary(raw)
		if summaryErr != nil {
			return summaryErr
		}
		status := 0
		if flow.ResponseStatus != nil {
			status = *flow.ResponseStatus
		}
		if _, err = statement.ExecContext(ctx, session.ID, flow.ID, flow.Method, flow.URL, status, index+1, summary, raw); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'import.har')", session.ID, session.OwnerID); err != nil {
		return err
	}
	return tx.Commit()
}
