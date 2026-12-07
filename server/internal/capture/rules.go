package capture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

const MaxRuleDocument = 64 * 1024

type Rule struct {
	Asset         *RuleAsset `json:"asset,omitempty"`
	ID            string     `json:"id"`
	Kind          string     `json:"kind"`
	Enabled       bool       `json:"enabled"`
	Phase         string     `json:"phase"`
	Dialect       string     `json:"dialect"`
	Filter        string     `json:"filter"`
	Name          string     `json:"name,omitempty"`
	Value         string     `json:"value"`
	Status        int        `json:"status,omitempty"`
	Timeout       int        `json:"timeout,omitempty"`
	TimeoutAction string     `json:"timeout_action,omitempty"`
}
type RuleDocument struct {
	Network   *NetworkProfile   `json:"network,omitempty"`
	Revision  uint64            `json:"revision"`
	Variables map[string]string `json:"variables"`
	Rules     []Rule            `json:"rules"`
}

func EmptyRules() RuleDocument { return RuleDocument{Variables: map[string]string{}, Rules: []Rule{}} }

var variablePattern = regexp.MustCompile(`\{\{\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*\}\}`)
var headerNamePattern = regexp.MustCompile("^[!#$%&'*+.^_" + string(rune(96)) + "|~a-zA-Z0-9-]+$")

func ExpandVariables(value string, variables map[string]string) (string, error) {
	missing := false
	result := variablePattern.ReplaceAllStringFunc(value, func(match string) string {
		key := variablePattern.FindStringSubmatch(match)[1]
		v, ok := variables[key]
		if !ok {
			missing = true
		}
		return v
	})
	if missing {
		return "", fmt.Errorf("配置引用了不存在的环境变量")
	}
	return result, nil
}
func ValidateRules(doc RuleDocument) error {
	if err := validateNetwork(doc.Network); err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > MaxRuleDocument {
		return fmt.Errorf("规则配置最多64 KiB")
	}
	if len(doc.Rules) > 30 || len(doc.Variables) > 32 {
		return fmt.Errorf("最多30条规则和32个变量")
	}
	for key, value := range doc.Variables {
		if !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`).MatchString(key) || len(value) > 8192 {
			return fmt.Errorf("变量名称或长度不合法")
		}
	}
	ids := map[string]bool{}
	delaySeconds := 0
	for _, r := range doc.Rules {
		if r.ID == "" || len(r.ID) > 80 || ids[r.ID] {
			return fmt.Errorf("规则标识缺失或重复")
		}
		ids[r.ID] = true
		if r.Phase != "request" && r.Phase != "response" {
			return fmt.Errorf("规则阶段只能是request或response")
		}
		if len(r.Filter) > 512 || r.Filter == "" {
			return fmt.Errorf("规则筛选表达式需为1～512字节")
		}
		value := r.Value
		var err error
		if r.Kind != "script" {
			value, err = ExpandVariables(r.Value, doc.Variables)
		}
		if err != nil {
			return err
		}
		if len(value) > 32768 {
			return fmt.Errorf("规则值展开后最多32 KiB")
		}
		if r.Kind == "host" {
			if r.Phase != "request" {
				return fmt.Errorf("Hosts规则仅支持请求阶段")
			}
			if r.Dialect != "host-exact" || net.ParseIP(value) == nil || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$`).MatchString(r.Filter) {
				return fmt.Errorf("Hosts规则需使用精确域名和IP地址")
			}
			continue
		}
		if r.Dialect != "mitmproxy" {
			return fmt.Errorf("不支持该过滤器方言")
		}
		switch r.Kind {
		case "script":
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("JS脚本不能为空")
			}
		case "delay":
			if r.Timeout < 1 || r.Timeout > 10 {
				return fmt.Errorf("HTTP延迟每条为1～10秒")
			}
			if r.Enabled {
				delaySeconds += r.Timeout
			}
			if delaySeconds > 30 {
				return fmt.Errorf("每会话启用的HTTP延迟累计最多30秒")
			}
		case "header":
			if !headerNamePattern.MatchString(r.Name) || strings.ContainsAny(value, "\r\n\x00") {
				return fmt.Errorf("Header名称或值不合法")
			}
			switch strings.ToLower(strings.TrimSpace(r.Name)) {
			case "content-length", "transfer-encoding", "connection", "keep-alive", "proxy-connection", "te", "trailer", "upgrade":
				return fmt.Errorf("禁止修改传输帧/连接级Header(%s)", r.Name)
			}
		case "body":
		case "mock_file":
			if r.Phase != "request" || r.Status < 200 || r.Status > 599 {
				return fmt.Errorf("文件Mock仅支持请求阶段及200～599状态码")
			}
			if err := validateAsset(r.Asset); err != nil {
				return err
			}
		case "block", "mock":
			if r.Phase != "request" || r.Status < 200 || r.Status > 599 {
				return fmt.Errorf("阻断/Mock仅支持请求阶段及200～599状态码")
			}
		case "map_remote":
			u, e := url.Parse(value)
			if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || r.Phase != "request" {
				return fmt.Errorf("Map Remote需为完整HTTP(S)地址")
			}
		case "breakpoint":
			if r.Timeout < 5 || r.Timeout > 120 || (r.TimeoutAction != "resume" && r.TimeoutAction != "abort") {
				return fmt.Errorf("断点需要5～120秒超时及明确的放行/中止策略")
			}
		default:
			return fmt.Errorf("不支持的规则类型")
		}
	}
	return nil
}
func (s Store) MigrateRules(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS capture_rule_versions(
 session_id CHAR(36) NOT NULL, revision BIGINT UNSIGNED NOT NULL, document JSON NOT NULL,
 created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY(session_id,revision)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	return err
}
func (s Store) Rules(ctx context.Context, id, owner string) (RuleDocument, error) {
	if _, err := s.Session(ctx, id, owner); err != nil {
		return RuleDocument{}, err
	}
	var raw []byte
	err := s.DB.QueryRowContext(ctx, "SELECT document FROM capture_rule_versions WHERE session_id=? ORDER BY revision DESC LIMIT 1", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return EmptyRules(), nil
	}
	if err != nil {
		return RuleDocument{}, err
	}
	var doc RuleDocument
	err = json.Unmarshal(raw, &doc)
	return doc, err
}
func (s Store) SaveRules(ctx context.Context, id, owner string, doc RuleDocument) (RuleDocument, error) {
	if doc.Variables == nil {
		doc.Variables = map[string]string{}
	}
	if doc.Rules == nil {
		doc.Rules = []Rule{}
	}
	if err := ValidateRules(doc); err != nil {
		return RuleDocument{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return RuleDocument{}, err
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM capture_sessions WHERE id=? AND owner_id=? FOR UPDATE", id, owner).Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return RuleDocument{}, err
	}
	if state != "draft" {
		return RuleDocument{}, fmt.Errorf("运行或历史会话的规则只读，请复制为新会话后修改")
	}
	var current uint64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision),0) FROM capture_rule_versions WHERE session_id=?", id).Scan(&current); err != nil {
		return RuleDocument{}, err
	}
	if current != doc.Revision {
		return RuleDocument{}, ErrConflict
	}
	if current >= 100 {
		return RuleDocument{}, ErrQuota
	}
	doc.Revision++
	raw, _ := json.Marshal(doc)
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_rule_versions(session_id,revision,document) VALUES(?,?,?)", id, doc.Revision, raw); err != nil {
		return RuleDocument{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO capture_audit_events(session_id,actor_id,action) VALUES(?,?,'rules.save')", id, owner); err != nil {
		return RuleDocument{}, err
	}
	if err = tx.Commit(); err != nil {
		return RuleDocument{}, err
	}
	return doc, nil
}
