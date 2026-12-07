package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	feishumodel "testcenter-server/feishu/model"
	"time"
)

// Use the existing bot and group, but bound every HTTP call and propagate task
// cancellation. Do not change shared notification clients for other features.
func sendBannerFeishuCard(ctx context.Context, card map[string]any) error {
	config, err := feishumodel.LoadConfig("data/feishu_config.json")
	if err != nil {
		return err
	}
	if config.AppID == "" || config.AppSecret == "" || config.GroupID == "" {
		return fmt.Errorf("飞书群机器人配置不完整")
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var auth struct {
		Code  *int   `json:"code"`
		Token string `json:"tenant_access_token"`
	}
	err = bannerFeishuPOST(ctx, client, "https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal", "", map[string]string{"app_id": config.AppID, "app_secret": config.AppSecret}, &auth)
	if err != nil {
		return err
	}
	if auth.Code == nil || *auth.Code != 0 || auth.Token == "" {
		return fmt.Errorf("飞书机器人认证失败")
	}
	var sent struct {
		Code *int `json:"code"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	err = bannerFeishuPOST(ctx, client, "https://open.feishu.cn/open-apis/im/v1/messages?receive_id_type=chat_id", auth.Token, map[string]string{"receive_id": config.GroupID, "msg_type": "interactive", "content": mustBannerJSON(card)}, &sent)
	if err != nil {
		return err
	}
	if sent.Code == nil {
		return fmt.Errorf("飞书版位报告响应缺少code")
	}
	if *sent.Code != 0 {
		return fmt.Errorf("飞书版位报告发送失败(code=%d)", *sent.Code)
	}
	if sent.Data.MessageID == "" {
		return fmt.Errorf("飞书版位报告响应缺少message_id，未标记发送成功")
	}
	return nil
}

func bannerFeishuPOST(ctx context.Context, client *http.Client, endpoint, token string, payload any, result any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("飞书请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("飞书HTTP %d", resp.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result); err != nil {
		return fmt.Errorf("飞书响应格式异常")
	}
	return nil
}
