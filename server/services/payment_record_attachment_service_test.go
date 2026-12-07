package services

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestPaymentSettlementMonthIsBusinessTimeInteger(t *testing.T) {
	for _, sample := range []struct {
		input string
		month int
	}{
		{"2026-11-12 10:00:00", 11}, {"2026-12-31 23:59:59", 12},
		{"2026-10-31T20:00:00Z", 11}, {"2026-12-31T20:00:00Z", 1},
	} {
		value, err := parsePaymentRecordTime(sample.input)
		if err != nil {
			t.Fatal(err)
		}
		fields := paymentRecordFeishuFields(PaymentRecord{PaymentTime: value}, "支付记录")
		month, ok := fields["结算月份"].(int)
		if !ok || month != sample.month {
			t.Fatalf("%s: expected integer %d, got %v", sample.input, sample.month, fields["结算月份"])
		}
	}
	// DATETIME is scanned as wall-clock components, not as an actual UTC instant.
	value := paymentRecordAPITime(time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC))
	if got := paymentRecordFeishuFields(PaymentRecord{PaymentTime: value}, "支付记录")["结算月份"]; got != 12 {
		t.Fatalf("DATETIME month shifted: %v", got)
	}
}

func TestPaymentAttachmentRoutesRequireAuthentication(t *testing.T) {
	for _, handler := range []gin.HandlerFunc{UploadPaymentAttachmentHandler, DownloadPaymentAttachmentHandler} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/payment-records/attachments/test", nil)
		handler(c)
		c.Writer.WriteHeaderNow()
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated attachment access: %d", w.Code)
		}
	}
}
