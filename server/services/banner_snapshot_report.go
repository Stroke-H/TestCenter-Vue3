package services

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func loadBannerReport(root, runID string) (BannerRunResult, error) {
	var result BannerRunResult
	if !languageRunIDPattern.MatchString(runID) {
		return result, errDramaReportInvalidID
	}
	dir := filepath.Join(testRunStorageRoot(root), runID)
	raw, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return result, err
	}
	var archive TestRunArchive
	if err = json.Unmarshal(raw, &archive); err != nil {
		return result, err
	}
	if archive.TestType != "drama" {
		return result, os.ErrNotExist
	}
	raw, err = os.ReadFile(filepath.Join(dir, "artifacts", "banner_snapshot.json"))
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(raw, &result)
	order := map[string]int{}
	for i, lang := range bannerSnapshotLanguages {
		order[lang] = i
	}
	sort.SliceStable(result.Languages, func(i, j int) bool { return order[result.Languages[i].Language] < order[result.Languages[j].Language] })
	return result, err
}

func GetDramaBannerReportHandler(c *gin.Context) { serveDramaBannerReport(c, projectRootDir()) }
func serveDramaBannerReport(c *gin.Context, root string) {
	c.Header("Cache-Control", "no-store")
	result, err := loadBannerReport(root, c.Param("runId"))
	if err != nil {
		if err == errDramaReportInvalidID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "报告编号无效"})
		} else if os.IsNotExist(err) {
			c.JSON(200, gin.H{"available": false, "message": "本报告未收录版位快照"})
		} else {
			c.JSON(500, gin.H{"error": "版位归档读取失败，不能按无变化解读"})
		}
		return
	}
	if lang := c.Query("lang"); lang != "" {
		for _, item := range result.Languages {
			if item.Language == lang {
				c.JSON(200, gin.H{"available": true, "day": result.Day, "item": item})
				return
			}
		}
		c.JSON(400, gin.H{"error": "语言未收录"})
		return
	}
	// Initial response includes only 13 language summaries, never drama lists.
	for i := range result.Languages {
		result.Languages[i].Data = nil
		result.Languages[i].Previous = nil
	}
	c.JSON(200, gin.H{"available": true, "result": result})
}

// Explicit, one-off attachment of existing DB snapshots. Never re-fetch admin
// data, change original test results, or update existing snapshot records.
func AttachBannerSnapshotToReport(ctx context.Context, reportID, snapshotRunID, day string) error {
	if !languageRunIDPattern.MatchString(reportID) {
		return fmt.Errorf("报告编号无效")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return fmt.Errorf("日期无效")
	}
	root := projectRootDir()
	dir := filepath.Join(testRunStorageRoot(root), reportID)
	raw, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return err
	}
	var archive TestRunArchive
	if err = json.Unmarshal(raw, &archive); err != nil {
		return err
	}
	if archive.TestType != "drama" || !strings.HasPrefix(strings.ReplaceAll(archive.StartedAt, "/", "-"), day) {
		return fmt.Errorf("目标不是指定日期的剧集播放报告，已阻止写入")
	}
	target := filepath.Join(dir, "artifacts", "banner_snapshot.json")
	if _, err = os.Stat(target); !os.IsNotExist(err) {
		return fmt.Errorf("目标已有版位附件或无法检查，拒绝覆盖")
	}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id,DATE_FORMAT(snapshot_day,'%Y-%m-%d'),captured_at,lang,status,payload,counts_json,comparison_json,error_text,scope FROM drama_banner_snapshots WHERE run_id=? ORDER BY lang`, snapshotRunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	result := BannerRunResult{RunID: snapshotRunID, Day: day, Languages: []BannerLanguageResult{}}
	seen := map[string]bool{}
	scope := ""
	for rows.Next() {
		var item BannerLanguageResult
		var date, status, payload, counts, comparison, rowScope string
		var captured time.Time
		if err = rows.Scan(&item.SnapshotID, &date, &captured, &item.Language, &status, &payload, &counts, &comparison, &item.Error, &rowScope); err != nil {
			return err
		}
		if date != day || status != "success" || seen[item.Language] || (scope != "" && scope != rowScope) {
			return fmt.Errorf("快照日期/状态/语言/环境不一致，已阻止写入")
		}
		scope = rowScope
		seen[item.Language] = true
		var data BannerData
		if err = json.Unmarshal([]byte(payload), &data); err != nil {
			return err
		}
		item.Data = &data
		item.CapturedAt = captured.In(acceptanceTodoLocation()).Format(time.RFC3339)
		if err = json.Unmarshal([]byte(counts), &item.Counts); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(comparison), &item.Comparison); err != nil {
			return err
		}
		result.Languages = append(result.Languages, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, lang := range bannerSnapshotLanguages {
		if !seen[lang] {
			return fmt.Errorf("缺少%s语言成功快照", lang)
		}
	}
	result.Environment = strings.SplitN(scope, "-", 2)[0]
	// O_EXCL ensures another process cannot be overwritten between check/write.
	content, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(content)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
