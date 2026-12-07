package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const paymentRecordFeishuTableNameEnv = "PAYMENT_RECORD_FEISHU_ALLOWED_TABLE_NAME"

// Fail closed before schema changes, attachment uploads, or record writes.
// Never fall back to another table in this Base, even when a configured ID is wrong.
func validatePaymentRecordFeishuTarget(ctx context.Context, token, appToken, tableID string) error {
	return checkPaymentRecordFeishuTarget(ctx, tableID, func(ctx context.Context, cursor string) ([]byte, error) {
		query := url.Values{"page_size": {"100"}}
		if cursor != "" {
			query.Set("page_token", cursor)
		}
		return paymentRecordFeishuRequest(ctx, http.MethodGet, "https://open.feishu.cn/open-apis/bitable/v1/apps/"+url.PathEscape(appToken)+"/tables?"+query.Encode(), token, nil)
	})
}

func checkPaymentRecordFeishuTarget(ctx context.Context, tableID string, readPage func(context.Context, string) ([]byte, error)) error {
	allowedPaymentRecordFeishuTableName := strings.TrimSpace(os.Getenv(paymentRecordFeishuTableNameEnv))
	if tableID == "" || allowedPaymentRecordFeishuTableName == "" {
		return fmt.Errorf("未配置支付同步目标表，已禁止写入")
	}
	cursor := ""
	seen := map[string]bool{}
	for {
		body, err := readPage(ctx, cursor)
		if err != nil {
			return fmt.Errorf("无法核验支付目标表，已禁止写入: %w", err)
		}
		var result struct {
			Code int `json:"code"`
			Data struct {
				Items []struct {
					TableID string `json:"table_id"`
					Name    string `json:"name"`
				} `json:"items"`
				HasMore   bool   `json:"has_more"`
				PageToken string `json:"page_token"`
			} `json:"data"`
		}
		if err = json.Unmarshal(body, &result); err != nil || result.Code != 0 {
			return fmt.Errorf("目标表校验响应异常，已禁止写入")
		}
		for _, table := range result.Data.Items {
			if table.TableID == tableID {
				if table.Name != allowedPaymentRecordFeishuTableName {
					return fmt.Errorf("支付同步只允许写入“%s”，配置的目标表名称不匹配，已禁止写入", allowedPaymentRecordFeishuTableName)
				}
				return nil
			}
		}
		if !result.Data.HasMore {
			break
		}
		next := result.Data.PageToken
		if next == "" || seen[next] {
			return fmt.Errorf("目标表分页异常，已禁止写入")
		}
		seen[next] = true
		cursor = next
	}
	return fmt.Errorf("配置的支付目标表不存在或不可访问，已禁止写入；仅允许“%s”", allowedPaymentRecordFeishuTableName)
}
