package services

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func paymentCorporateOrderNoValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// The 25th belongs to the first period; bounds are Shanghai wall-clock times.
func paymentCorporateOrderPeriod(paidAt time.Time) (time.Time, time.Time) {
	paidAt = paidAt.In(paymentRecordLocation())
	start := time.Date(paidAt.Year(), paidAt.Month(), 1, 0, 0, 0, 0, paymentRecordLocation())
	split := start.AddDate(0, 0, 25)
	if paidAt.Before(split) {
		return start, split
	}
	return split, start.AddDate(0, 1, 0)
}

func paymentCorporateOrderSuggestionQuery(paidAt time.Time) (string, []any) {
	start, end := paymentCorporateOrderPeriod(paidAt)
	return `SELECT corporate_order_no FROM payment_records
		WHERE payment_time >= ? AND payment_time < ? AND payment_time <= ?
		AND TRIM(corporate_order_no) <> ''
		ORDER BY created_at DESC, id DESC LIMIT 1`, []any{
			start.Format("2006-01-02 15:04:05"), end.Format("2006-01-02 15:04:05"),
			paidAt.In(paymentRecordLocation()).Format("2006-01-02 15:04:05"),
		}
}

func GetPaymentCorporateOrderSuggestionHandler(c *gin.Context) {
	if _, err := CurrentUserFromRequest(c); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "登录状态已失效，请重新登录"})
		return
	}
	paidAt, err := parsePaymentRecordTime(c.Query("payment_time"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err := ensurePaymentRecordsTable(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取对公单号失败"})
		return
	}
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取对公单号失败"})
		return
	}
	query, args := paymentCorporateOrderSuggestionQuery(paidAt)
	var orderNo string
	if err := db.QueryRowContext(ctx, query, args...).Scan(&orderNo); err != nil && err != sql.ErrNoRows {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "读取对公单号失败，请手动填写或留空"})
		return
	}
	start, end := paymentCorporateOrderPeriod(paidAt)
	c.JSON(http.StatusOK, gin.H{
		"corporate_order_no": strings.TrimSpace(orderNo),
		"period_label":       start.Format("2006-01-02") + " ～ " + end.AddDate(0, 0, -1).Format("2006-01-02"),
	})
}
