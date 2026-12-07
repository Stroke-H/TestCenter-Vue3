package capture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type RuleVersionSummary struct {
	Revision      uint64 `json:"revision"`
	CreatedAt     string `json:"created_at"`
	RuleCount     int    `json:"rule_count"`
	VariableCount int    `json:"variable_count"`
}

// Summaries only: do not eagerly load up to 100 private configuration documents.
func (s Store) RuleHistory(ctx context.Context, id, owner string) ([]RuleVersionSummary, error) {
	if _, err := s.Session(ctx, id, owner); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT revision,CAST(created_at AS CHAR),JSON_LENGTH(document,'$.rules'),JSON_LENGTH(document,'$.variables') FROM capture_rule_versions WHERE session_id=? ORDER BY revision DESC LIMIT 100", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RuleVersionSummary{}
	for rows.Next() {
		var item RuleVersionSummary
		if err := rows.Scan(&item.Revision, &item.CreatedAt, &item.RuleCount, &item.VariableCount); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s Store) RuleVersion(ctx context.Context, id, owner string, revision uint64) (RuleDocument, error) {
	if _, err := s.Session(ctx, id, owner); err != nil {
		return RuleDocument{}, err
	}
	var raw []byte
	err := s.DB.QueryRowContext(ctx, "SELECT document FROM capture_rule_versions WHERE session_id=? AND revision=?", id, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return RuleDocument{}, ErrNotFound
	}
	if err != nil {
		return RuleDocument{}, err
	}
	var doc RuleDocument
	err = json.Unmarshal(raw, &doc)
	return doc, err
}
