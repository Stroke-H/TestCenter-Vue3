package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type BannerDrama struct {
	Title   string `json:"title"`
	CNTitle string `json:"cn_title"`
	IntID   string `json:"int_id"`
}
type BannerPlacement struct {
	ID       string          `json:"id,omitempty"`
	Title    string          `json:"title,omitempty"`
	Type     string          `json:"type"`
	Rank     bool            `json:"rank"`
	Label    json.RawMessage `json:"label,omitempty"`
	DramaNum *int            `json:"drama_num,omitempty"`
	Dramas   []BannerDrama   `json:"drama_alg,omitempty"`
}
type BannerData struct {
	Total      int               `json:"total"`
	Placements []BannerPlacement `json:"data"`
}
type BannerCounts struct {
	Total            int `json:"total"`
	Rank             int `json:"rank"`
	Associations     int `json:"associations"`
	UniqueDramas     int `json:"unique_dramas"`
	ConfiguredDramas int `json:"configured_dramas"`
}
type BannerComparison struct {
	BaselineID string   `json:"baseline_id,omitempty"`
	Status     string   `json:"status"`
	Added      []string `json:"added,omitempty"`
	Removed    []string `json:"removed,omitempty"`
	Modified   []string `json:"modified,omitempty"`
}

func bannerInteger(raw json.RawMessage) (int, error) {
	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, "\"") {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("无效非负整数")
	}
	return n, nil
}
func parseBannerPage(raw []byte) (int, []BannerPlacement, error) {
	var envelope struct {
		Code  *int            `json:"code"`
		Total json.RawMessage `json:"total"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return 0, nil, fmt.Errorf("版位响应不是JSON")
	}
	if envelope.Code == nil || *envelope.Code != 0 {
		return 0, nil, fmt.Errorf("版位接口返回业务错误")
	}
	total, err := bannerInteger(envelope.Total)
	if err != nil {
		return 0, nil, fmt.Errorf("版位total缺失或无效")
	}
	var rows []map[string]json.RawMessage
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return 0, nil, fmt.Errorf("版位data缺失")
	}
	if err = json.Unmarshal(envelope.Data, &rows); err != nil {
		return 0, nil, fmt.Errorf("版位data不是数组")
	}
	placements := make([]BannerPlacement, 0, len(rows))
	for _, row := range rows {
		var b BannerPlacement
		if json.Unmarshal(row["id"], &b.ID) != nil || b.ID == "" {
			return 0, nil, fmt.Errorf("版位缺少稳定id，不能安全校验分页")
		}
		if json.Unmarshal(row["type"], &b.Type) != nil || b.Type == "" {
			return 0, nil, fmt.Errorf("版位type缺失")
		}
		b.Rank = b.Type == "rank"
		if b.Rank {
			placements = append(placements, b)
			continue
		}
		if json.Unmarshal(row["title"], &b.Title) != nil {
			return 0, nil, fmt.Errorf("非rank版位title缺失或无效")
		}
		b.Label = row["label"]
		if v, ok := row["drama_num"]; ok && string(v) != "null" {
			// Preserve upstream signed values (e.g. automatic-count sentinels),
			// rather than rejecting a valid snapshot or silently replacing them.
			text := strings.TrimSpace(string(v))
			if strings.HasPrefix(text, "\"") {
				_ = json.Unmarshal(v, &text)
			}
			n, e := strconv.Atoi(text)
			if e != nil {
				return 0, nil, fmt.Errorf("drama_num格式异常")
			}
			b.DramaNum = &n
		}
		var dramas []struct {
			Title   string          `json:"title"`
			CNTitle string          `json:"cn_title"`
			IntID   json.RawMessage `json:"int_id"`
		}
		v, ok := row["drama_alg"]
		if !ok || string(v) == "null" {
			return 0, nil, fmt.Errorf("非rank版位缺少drama_alg，不能保存为正常快照")
		}
		if err = json.Unmarshal(v, &dramas); err != nil {
			return 0, nil, fmt.Errorf("drama_alg不是数组")
		}
		b.Dramas = make([]BannerDrama, 0, len(dramas))
		for _, d := range dramas {
			n, e := bannerInteger(d.IntID)
			if e != nil {
				return 0, nil, fmt.Errorf("drama_alg.int_id缺失或无效")
			}
			b.Dramas = append(b.Dramas, BannerDrama{d.Title, d.CNTitle, strconv.Itoa(n)})
		}
		placements = append(placements, b)
	}
	return total, placements, nil
}
func canonicalBanner(b BannerPlacement) string {
	b.ID = ""
	if b.Rank {
		return `{"type":"rank","rank":true}`
	}
	b.Dramas = append([]BannerDrama{}, b.Dramas...)
	sort.Slice(b.Dramas, func(i, j int) bool { return mustBannerJSON(b.Dramas[i]) < mustBannerJSON(b.Dramas[j]) })
	// json.Marshal canonicalizes nested object key order in label values as well.
	var value any
	_ = json.Unmarshal([]byte(mustBannerJSON(b)), &value)
	return mustBannerJSON(value)
}
func bannerFingerprint(data BannerData) string {
	rows := make([]string, 0, len(data.Placements))
	for _, b := range data.Placements {
		rows = append(rows, canonicalBanner(b))
	}
	sort.Strings(rows)
	sum := sha256.Sum256([]byte(mustBannerJSON(struct {
		Total int
		Rows  []string
	}{data.Total, rows})))
	return hex.EncodeToString(sum[:])
}
func bannerCounts(data BannerData) BannerCounts {
	c := BannerCounts{Total: data.Total}
	unique := map[string]bool{}
	for _, b := range data.Placements {
		if b.Rank {
			c.Rank++
			continue
		}
		if b.DramaNum != nil && *b.DramaNum >= 0 {
			c.ConfiguredDramas += *b.DramaNum
		}
		c.Associations += len(b.Dramas)
		for _, d := range b.Dramas {
			unique[d.IntID] = true
		}
	}
	c.UniqueDramas = len(unique)
	return c
}
func compareBannerData(previous, current BannerData) BannerComparison {
	c := BannerComparison{Status: "unchanged"}
	if bannerFingerprint(previous) == bannerFingerprint(current) {
		return c
	}
	c.Status = "changed"
	old := map[string]BannerPlacement{}
	fresh := map[string]BannerPlacement{}
	for _, b := range previous.Placements {
		old[b.ID] = b
	}
	for _, b := range current.Placements {
		fresh[b.ID] = b
	}
	for id, b := range fresh {
		p, ok := old[id]
		if !ok {
			c.Added = append(c.Added, firstNonEmpty(b.Title, "rank版位"))
		} else if canonicalBanner(p) != canonicalBanner(b) {
			c.Modified = append(c.Modified, firstNonEmpty(b.Title, "rank版位"))
		}
	}
	for id, b := range old {
		if _, ok := fresh[id]; !ok {
			c.Removed = append(c.Removed, firstNonEmpty(b.Title, "rank版位"))
		}
	}
	sort.Strings(c.Added)
	sort.Strings(c.Removed)
	sort.Strings(c.Modified)
	return c
}

// Reserved extension point. No AI provider is connected or invoked.
type BannerChangeAIReviewer interface {
	Review(language string, previous, current BannerData) (string, error)
}
