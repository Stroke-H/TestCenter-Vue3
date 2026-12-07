package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

var bannerSnapshotLanguages = []string{"en", "ja", "es", "id", "ko", "fr", "th", "ms", "zh-TW", "pt", "ar", "tr", "de"}

const bannerSnapshotApp = "com.company.shortsdrama.wave"
const bannerSnapshotGroup = "66f27de320906202d17a9657"

func bannerAdminClient(ctx context.Context, environment string) (*http.Client, *url.URL, string, error) {
	profile := getDramaProfile(environment)
	base, err := url.Parse(profile.LoginURL)
	if err != nil || base.Host == "" {
		return nil, nil, "", fmt.Errorf("运营后台地址无效")
	}
	if profile.Email == "" || profile.Password == "" {
		return nil, nil, "", fmt.Errorf("运营后台认证未配置")
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := json.Marshal(map[string]string{"app": "com.shorts.wave.drama", "email": profile.Email, "password": profile.Password})
	req, err := http.NewRequestWithContext(ctx, "POST", base.String(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, "", fmt.Errorf("运营后台认证连接失败")
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, "", fmt.Errorf("运营后台认证HTTP %d", resp.StatusCode)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "x-token" && cookie.Value != "" {
			return client, base, cookie.Value, nil
		}
	}
	return nil, nil, "", fmt.Errorf("运营后台认证未返回x-token")
}

func fetchBannerData(ctx context.Context, client *http.Client, base *url.URL, token, language string) (BannerData, error) {
	result := BannerData{}
	seen := map[string]bool{}
	for page := 1; page <= 1000; page++ {
		endpoint := *base
		endpoint.Path = "/api/management/banner/list"
		endpoint.RawQuery = url.Values{"app": {bannerSnapshotApp}, "strategy": {"f1"}, "lang": {language}, "app_group": {bannerSnapshotGroup}, "page": {fmt.Sprint(page)}, "page_size": {"100"}}.Encode()
		req, err := http.NewRequestWithContext(ctx, "GET", endpoint.String(), nil)
		if err != nil {
			return result, err
		}
		req.AddCookie(&http.Cookie{Name: "x-token", Value: token})
		resp, err := client.Do(req)
		if err != nil {
			return result, fmt.Errorf("版位请求失败: %w", err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
		resp.Body.Close()
		if readErr != nil || len(raw) > 16<<20 {
			return result, fmt.Errorf("版位响应读取失败或超过16MB")
		}
		if resp.StatusCode != 200 {
			return result, fmt.Errorf("版位HTTP %d", resp.StatusCode)
		}
		total, rows, err := parseBannerPage(raw)
		if err != nil {
			return result, err
		}
		if page == 1 {
			result.Total = total
		} else if total != result.Total {
			return result, fmt.Errorf("分页期间total发生变化，请重试")
		}
		for _, b := range rows {
			if seen[b.ID] {
				return result, fmt.Errorf("版位分页重复，拒绝保存不完整快照")
			}
			seen[b.ID] = true
			result.Placements = append(result.Placements, b)
		}
		if len(result.Placements) == total {
			return result, nil
		}
		if len(rows) == 0 || len(result.Placements) > total {
			return result, fmt.Errorf("版位分页数量与total不一致")
		}
	}
	return result, fmt.Errorf("版位分页超过安全上限")
}
func mustBannerJSON(value any) string { b, _ := json.Marshal(value); return string(b) }
