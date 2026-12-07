package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestPaymentFeishuOnlyAllowsConfiguredTable(t *testing.T) {
	t.Setenv(paymentRecordFeishuTableNameEnv, "Synthetic payment target")
	for _, sample := range []struct {
		id, name string
		allow    bool
	}{
		{"target", "Synthetic payment target", true},
		{"target", "Other synthetic table", false},
		{"target", "三方支付记录", false},
		{"missing", "Synthetic payment target", false},
		{"", "Synthetic payment target", false},
	} {
		reader := func(context.Context, string) ([]byte, error) {
			return json.Marshal(map[string]any{"code": 0, "data": map[string]any{"items": []map[string]string{{"table_id": "target", "name": sample.name}}, "has_more": false}})
		}
		err := checkPaymentRecordFeishuTarget(context.Background(), sample.id, reader)
		if (err == nil) != sample.allow {
			t.Fatalf("target %q name %q: %v", sample.id, sample.name, err)
		}
	}
}
func TestPaymentFeishuGuardFailsClosed(t *testing.T) {
	t.Setenv(paymentRecordFeishuTableNameEnv, "Synthetic payment target")
	for _, body := range []string{`bad-json`, `{"code":403}`, `{"code":0,"data":{"has_more":true}}`, `{"code":0,"data":{"has_more":true,"page_token":"repeat"}}`} {
		if err := checkPaymentRecordFeishuTarget(context.Background(), "target", func(context.Context, string) ([]byte, error) { return []byte(body), nil }); err == nil {
			t.Fatal("unsafe response accepted")
		}
	}
	if err := checkPaymentRecordFeishuTarget(context.Background(), "target", func(context.Context, string) ([]byte, error) { return nil, errors.New("denied") }); err == nil {
		t.Fatal("permission failure accepted")
	}
}
