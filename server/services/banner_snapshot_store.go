package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type BannerLanguageResult struct {
	CapturedAt string           `json:"captured_at,omitempty"`
	Data       *BannerData      `json:"data,omitempty"`
	Previous   *BannerData      `json:"previous,omitempty"`
	Language   string           `json:"language"`
	SnapshotID string           `json:"snapshot_id,omitempty"`
	Counts     BannerCounts     `json:"counts"`
	Comparison BannerComparison `json:"comparison"`
	Error      string           `json:"error,omitempty"`
}
type BannerRunResult struct {
	RunID             string                 `json:"run_id"`
	Day               string                 `json:"day"`
	Environment       string                 `json:"environment"`
	Languages         []BannerLanguageResult `json:"languages"`
	Weekly            []string               `json:"weekly,omitempty"`
	NotificationError string                 `json:"notification_error,omitempty"`
}

func ensureBannerSchema(ctx context.Context, db *sql.DB) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS drama_banner_snapshots (
 id VARCHAR(64) PRIMARY KEY, run_id VARCHAR(64) NOT NULL, snapshot_day DATE NOT NULL,
 captured_at DATETIME(6) NOT NULL, scope VARCHAR(64) NOT NULL, lang VARCHAR(16) NOT NULL,
 status VARCHAR(16) NOT NULL, payload LONGTEXT NOT NULL, fingerprint VARCHAR(64) NOT NULL,
 counts_json TEXT NOT NULL, comparison_json TEXT NOT NULL, error_text TEXT NOT NULL,
 INDEX idx_banner_history(scope,lang,snapshot_day,status,captured_at)
 ) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS drama_banner_notices (
 scope VARCHAR(64) NOT NULL, report_day DATE NOT NULL, kind VARCHAR(16) NOT NULL,
 status VARCHAR(16) NOT NULL, claimed_at DATETIME NOT NULL,
 PRIMARY KEY(scope,report_day,kind)
 ) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func bannerPrevious(ctx context.Context, db *sql.DB, scope, lang, day string) (BannerData, string, error) {
	var raw, id string
	err := db.QueryRowContext(ctx, `SELECT id,payload FROM drama_banner_snapshots WHERE scope=? AND lang=? AND snapshot_day=? AND status='success' ORDER BY captured_at DESC,id DESC LIMIT 1`, scope, lang, day).Scan(&id, &raw)
	var data BannerData
	if err == nil {
		err = json.Unmarshal([]byte(raw), &data)
	}
	return data, id, err
}

// Scope includes the fixed endpoint parameters, preventing cross-environment comparisons.
func RunBannerSnapshot(ctx context.Context, environment string, notify bool) (BannerRunResult, error) {
	now := time.Now().In(acceptanceTodoLocation())
	env := "test"
	if strings.Contains(environment, "正式") || strings.EqualFold(environment, "prod") {
		env = "prod"
	} else if strings.Contains(strings.ToLower(environment), "gray") || strings.Contains(environment, "灰") {
		env = "gray"
	}
	scope := env + "-wave-f1-66f27de320906202d17a9657"
	result := BannerRunResult{RunID: uuid.NewString(), Day: now.Format("2006-01-02"), Environment: env, Languages: make([]BannerLanguageResult, len(bannerSnapshotLanguages))}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return result, err
	}
	if err = ensureBannerSchema(ctx, db); err != nil {
		return result, err
	}
	client, base, token, authErr := bannerAdminClient(ctx, environment)
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	for i, lang := range bannerSnapshotLanguages {
		wg.Add(1)
		go func(i int, lang string) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			item := BannerLanguageResult{Language: lang, SnapshotID: uuid.NewString(), Comparison: BannerComparison{Status: "failed"}}
			var data BannerData
			err := authErr
			if err == nil {
				data, err = fetchBannerData(ctx, client, base, token, lang)
			}
			status := "success"
			fingerprint := ""
			payload := "{}"
			if err != nil {
				status = "failed"
				item.Error = err.Error()
			} else {
				item.CapturedAt = time.Now().In(acceptanceTodoLocation()).Format(time.RFC3339)
				item.Data = &data
				item.Counts = bannerCounts(data)
				fingerprint = bannerFingerprint(data)
				payload = mustBannerJSON(data)
				previous, id, e := bannerPrevious(ctx, db, scope, lang, now.AddDate(0, 0, -1).Format("2006-01-02"))
				if e == sql.ErrNoRows {
					item.Comparison.Status = "no_baseline"
				} else if e != nil {
					item.Comparison.Status = "baseline_error"
					item.Error = "前日基线读取失败"
				} else {
					item.Previous = &previous
					item.Comparison = compareBannerData(previous, data)
					item.Comparison.BaselineID = id
				}
			}
			_, saveErr := db.ExecContext(ctx, `INSERT INTO drama_banner_snapshots(id,run_id,snapshot_day,captured_at,scope,lang,status,payload,fingerprint,counts_json,comparison_json,error_text) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, item.SnapshotID, result.RunID, result.Day, time.Now().UTC(), scope, lang, status, payload, fingerprint, mustBannerJSON(item.Counts), mustBannerJSON(item.Comparison), item.Error)
			if saveErr != nil {
				item.SnapshotID = ""
				item.Comparison.Status = "failed"
				item.Error = "快照写入失败: " + saveErr.Error()
			}
			result.Languages[i] = item
		}(i, lang)
	}
	wg.Wait()
	if now.Weekday() == time.Monday {
		result.Weekly, err = bannerWeekly(ctx, db, scope, now)
		if err != nil {
			result.NotificationError = "周趋势读取失败: " + err.Error()
		}
	}
	if notify {
		var lines []string
		for _, item := range result.Languages {
			state := map[string]string{"changed": "有变化", "unchanged": "无变化", "no_baseline": "无前日基线", "failed": "采集/存储失败", "baseline_error": "基线异常"}[item.Comparison.Status]
			line := fmt.Sprintf("**%s** %s · 版位 %d / 剧集关联 %d / 去重剧集 %d", item.Language, state, item.Counts.Total, item.Counts.Associations, item.Counts.UniqueDramas)
			if item.Comparison.Status == "changed" {
				line += fmt.Sprintf("（新增%d、移除%d、内容变更%d）", len(item.Comparison.Added), len(item.Comparison.Removed), len(item.Comparison.Modified))
			}
			if item.Error != "" {
				line += " · " + item.Error
			}
			lines = append(lines, line)
		}
		if e := sendBannerNotice(ctx, db, scope, result.Day, "daily", "版位每日对比 · "+result.Day, strings.Join(lines, "\n")); e != nil {
			result.NotificationError += " 日报发送失败: " + e.Error()
		}
		if len(result.Weekly) > 0 {
			if e := sendBannerNotice(ctx, db, scope, result.Day, "weekly", "版位上周趋势", strings.Join(result.Weekly, "\n")); e != nil {
				result.NotificationError += " 周报发送失败: " + e.Error()
			}
		}
	}
	failures := 0
	for _, item := range result.Languages {
		if item.Error != "" {
			failures++
		}
	}
	if failures > 0 {
		return result, fmt.Errorf("%d种语言采集、存储或对比异常", failures)
	}
	if result.NotificationError != "" {
		return result, fmt.Errorf("%s", result.NotificationError)
	}
	return result, nil
}

func bannerWeekly(ctx context.Context, db *sql.DB, scope string, monday time.Time) ([]string, error) {
	start := monday.AddDate(0, 0, -7)
	var lines []string
	lines = append(lines, start.Format("01-02")+"～"+monday.AddDate(0, 0, -1).Format("01-02")+"；每日数字=版位/关联剧集/去重剧集，—表示缺失，净变化仅比较首末可用日期。")
	for _, lang := range bannerSnapshotLanguages {
		var days []string
		coverage := 0
		var first, last BannerCounts
		firstDay, lastDay := "", ""
		for d := 0; d < 7; d++ {
			day := start.AddDate(0, 0, d).Format("2006-01-02")
			data, _, err := bannerPrevious(ctx, db, scope, lang, day)
			if err == sql.ErrNoRows {
				days = append(days, "—")
				continue
			}
			if err != nil {
				return nil, err
			}
			counts := bannerCounts(data)
			days = append(days, fmt.Sprintf("%d/%d/%d", counts.Total, counts.Associations, counts.UniqueDramas))
			if coverage == 0 {
				first = counts
				firstDay = day
			}
			last = counts
			lastDay = day
			coverage++
		}
		line := fmt.Sprintf("**%s** %s（%d/7天）", lang, strings.Join(days, " → "), coverage)
		if coverage >= 2 {
			line += fmt.Sprintf("；%s～%s净变化 %+d/%+d/%+d", firstDay, lastDay, last.Total-first.Total, last.Associations-first.Associations, last.UniqueDramas-first.UniqueDramas)
		} else {
			line += "；历史不足，暂不判断趋势"
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func sendBannerNotice(ctx context.Context, db *sql.DB, scope, day, kind, title, content string) error {
	if _, err := db.ExecContext(ctx, `INSERT IGNORE INTO drama_banner_notices(scope,report_day,kind,status,claimed_at) VALUES(?,?,?,'pending',UTC_TIMESTAMP())`, scope, day, kind); err != nil {
		return err
	}
	claim, err := db.ExecContext(ctx, `UPDATE drama_banner_notices SET status='sending',claimed_at=UTC_TIMESTAMP() WHERE scope=? AND report_day=? AND kind=? AND (status='pending' OR (status='sending' AND claimed_at<DATE_SUB(UTC_TIMESTAMP(),INTERVAL 10 MINUTE)))`, scope, day, kind)
	if err != nil {
		return err
	}
	n, err := claim.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	err = sendBannerFeishuCard(ctx, map[string]any{"config": map[string]any{"wide_screen_mode": true}, "header": map[string]any{"title": map[string]any{"tag": "plain_text", "content": title}, "template": "blue"}, "elements": []any{map[string]any{"tag": "markdown", "content": content}}})
	status := "sent"
	if err != nil {
		status = "pending"
	}
	_, saveErr := db.ExecContext(ctx, `UPDATE drama_banner_notices SET status=? WHERE scope=? AND report_day=? AND kind=?`, status, scope, day, kind)
	if err != nil {
		return err
	}
	return saveErr
}

func runBannerSnapshotAppend(ctx context.Context, environment, rootDir, reportDir string, output func(string)) {
	if ctx.Err() != nil {
		return
	}
	if output == nil {
		output = func(s string) { log.Print(s) }
	}
	output("[版位检查] 开始追加采集13种语言（不改变播放检测规则）")
	child, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	result, err := RunBannerSnapshot(child, environment, true)
	if writeErr := writeDramaJSON(filepath.Join(rootDir, reportDir, "banner_snapshot.json"), result); writeErr != nil {
		output("[版位检查] 结果文件保存失败: " + writeErr.Error())
	}
	if err != nil {
		output("[版位检查] 异常: " + err.Error())
	} else {
		output("[版位检查] 完成：13种语言已保存并完成日报/周报处理")
	}
}
