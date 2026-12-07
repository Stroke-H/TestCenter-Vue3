package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPaymentCorporateOrderPeriod(t *testing.T) {
	for _, sample := range []struct{ input, start, end string }{
		{"2026-12-01 00:00:00", "2026-12-01", "2026-12-26"},
		{"2026-12-25 23:59:59", "2026-12-01", "2026-12-26"},
		{"2026-12-26 00:00:00", "2026-12-26", "2027-01-01"},
		{"2026-12-31 23:59:59", "2026-12-26", "2027-01-01"},
		{"2027-01-01 00:00:00", "2027-01-01", "2027-01-26"},
		{"2026-02-28 23:59:59", "2026-02-26", "2026-03-01"},
		{"2028-02-29 23:59:59", "2028-02-26", "2028-03-01"},
		{"2026-04-30 23:59:59", "2026-04-26", "2026-05-01"},
		{"2026-12-25T16:00:00Z", "2026-12-26", "2027-01-01"},
	} {
		t.Run(sample.input, func(t *testing.T) {
			paidAt, err := parsePaymentRecordTime(sample.input)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []time.Time{paidAt, paidAt.UTC()} {
				start, end := paymentCorporateOrderPeriod(value)
				if start.Format("2006-01-02") != sample.start || end.Format("2006-01-02") != sample.end || value.Before(start) || !value.Before(end) {
					t.Fatalf("period %s = [%s,%s), want [%s,%s)", value, start, end, sample.start, sample.end)
				}
			}
		})
	}
}

func TestPaymentCorporateOrderSuggestionQuery(t *testing.T) {
	paidAt, _ := parsePaymentRecordTime("2026-12-25 23:59:59")
	query, args := paymentCorporateOrderSuggestionQuery(paidAt)
	if len(args) != 3 || args[0] != "2026-12-01 00:00:00" || args[1] != "2026-12-26 00:00:00" || args[2] != "2026-12-25 23:59:59" {
		t.Fatalf("wrong Shanghai period bounds: %v", args)
	}
	for _, invariant := range []string{"payment_time >= ?", "payment_time < ?", "payment_time <= ?", "TRIM(corporate_order_no) <> ''", "ORDER BY created_at DESC, id DESC LIMIT 1"} {
		if !strings.Contains(query, invariant) {
			t.Fatalf("missing query constraint %q", invariant)
		}
	}
}

func TestPaymentCorporateOrderOptionalRequest(t *testing.T) {
	for _, value := range []string{"", `,"corporate_order_no":null`, `,"corporate_order_no":""`, `,"corporate_order_no":"  001-test-order  "`} {
		var request CreatePaymentRecordRequest
		if err := json.Unmarshal([]byte(`{"payment_time":"2026-12-25 10:00:00","payer":"test","amount":3.99,"consumer_app":"test"`+value+`}`), &request); err != nil {
			t.Fatal(err)
		}
		normalized, _, err := normalizePaymentRecordRequest(request)
		if err != nil {
			t.Fatal(err)
		}
		if value == "" || strings.Contains(value, "null") {
			if normalized.CorporateOrderNo != nil {
				t.Fatal("omitted/null must preserve old values on update")
			}
		} else if normalized.CorporateOrderNo == nil {
			t.Fatal("explicit value/clear lost")
		}
		if strings.Contains(value, "001-") && paymentCorporateOrderNoValue(normalized.CorporateOrderNo) != "001-test-order" {
			t.Fatal("leading zero or trimming broken")
		}
	}
	tooLong := strings.Repeat("号", 129)
	_, _, err := normalizePaymentRecordRequest(CreatePaymentRecordRequest{CorporateOrderNo: &tooLong})
	if err == nil || !strings.Contains(err.Error(), "128") {
		t.Fatal("overlong order number accepted")
	}
}

func TestPaymentCorporateOrderFeishuMapping(t *testing.T) {
	for _, sample := range []struct {
		name, value, recordID string
		clear, present        bool
		want                  any
	}{
		{"blank create", "", "", false, false, nil},
		{"whitespace", "  ", "", false, false, nil},
		{"text preserves zeros", " 001-test ", "", false, true, "001-test"},
		{"status update preserves", "001-test", "remote-id", false, true, "001-test"},
		{"blank legacy update", "", "remote-id", false, false, nil},
		{"explicit clear", "", "remote-id", true, true, nil},
		{"unsynced blank", "", "", true, false, nil},
	} {
		t.Run(sample.name, func(t *testing.T) {
			fields := paymentRecordFeishuFields(PaymentRecord{CorporateOrderNo: sample.value, FeishuRecordID: sample.recordID, clearCorporateOrderNo: sample.clear}, "支付记录")
			got, present := fields[paymentRecordCorporateOrderField]
			if present != sample.present || got != sample.want {
				t.Fatalf("mapping got (%v,%v), want (%v,%v)", got, present, sample.want, sample.present)
			}
		})
	}
	for _, sample := range []struct {
		fields []paymentRecordFeishuField
		valid  bool
	}{
		{nil, false},
		{[]paymentRecordFeishuField{{FieldName: "对公单号", Type: 1}}, true},
		{[]paymentRecordFeishuField{{FieldName: "对公单号", Type: 2}}, false},
		{[]paymentRecordFeishuField{{FieldName: "对公账号", Type: 1}}, false},
	} {
		if err := validatePaymentCorporateOrderFeishuField(sample.fields); (err == nil) != sample.valid {
			t.Fatalf("field validation: %v", err)
		}
	}
}
