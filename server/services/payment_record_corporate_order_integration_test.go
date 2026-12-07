package services

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Opt in only after applying the approved column migration. All synthetic
// records live in one transaction and are rolled back; no Feishu calls occur.
func TestPaymentCorporateOrderSQLRoundTrip(t *testing.T) {
	if os.Getenv("TESTCENTER_PAYMENT_CORPORATE_DB_TEST") != "1" {
		t.Skip("requires explicit local database integration-test opt-in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, cfg, err := DatabaseManager.DB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" && cfg.Host != "localhost" {
		t.Fatal("integration test is restricted to the local database")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	prefix := "corporate-test-" + uuid.NewString()
	fixtures := []struct{ paid, created, order string }{
		{"2092-02-01 10:00:00", "2092-02-01 11:00:00", "001-first"},
		{"2092-02-25 10:00:00", "2092-02-25 11:00:00", "002-latest"},
		{"2092-02-26 10:00:00", "2092-02-26 11:00:00", "003-second-period"},
		{"2092-02-27 10:00:00", "2092-02-27 11:00:00", ""},
		{"2092-03-01 10:00:00", "2092-03-01 11:00:00", "004-new-month"},
	}
	ids := make([]string, 0, len(fixtures))
	for _, fixture := range fixtures {
		id := prefix + "-" + strconv.Itoa(len(ids))
		ids = append(ids, id)
		_, err := tx.ExecContext(ctx, `INSERT INTO payment_records
			(id,payment_time,payer,amount,currency,payment_method,consumer_app,remark,created_by_id,created_by_name,created_at,updated_at,corporate_order_no)
			VALUES (?,?,?,3.99,'USD','Stripe','synthetic-test','',?,?,?, ?,?)`,
			id, fixture.paid, "synthetic-test", "synthetic-test", "synthetic-test", fixture.created, fixture.created, fixture.order)
		if err != nil {
			t.Fatal(err)
		}
	}
	lookup := func(date, want string) {
		t.Helper()
		paidAt, err := parsePaymentRecordTime(date)
		if err != nil {
			t.Fatal(err)
		}
		query, args := paymentCorporateOrderSuggestionQuery(paidAt)
		var got string
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&got); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("lookup at %s got %q, want %q", date, got, want)
		}
	}
	lookup("2092-02-24 23:59:59", "001-first")
	lookup("2092-02-25 23:59:59", "002-latest")
	lookup("2092-02-26 00:00:00", "")
	lookup("2092-02-27 23:59:59", "003-second-period")
	lookup("2092-02-29 23:59:59", "003-second-period")
	lookup("2092-03-01 23:59:59", "004-new-month")
	lookup("2092-03-26 00:00:00", "")
	if _, err := tx.ExecContext(ctx, `UPDATE payment_records SET corporate_order_no=COALESCE(?,corporate_order_no) WHERE id=?`, nil, ids[0]); err != nil {
		t.Fatal(err)
	}
	lookup("2092-02-24 23:59:59", "001-first")
	if _, err := tx.ExecContext(ctx, `UPDATE payment_records SET corporate_order_no=COALESCE(?,corporate_order_no) WHERE id=?`, "", ids[1]); err != nil {
		t.Fatal(err)
	}
	lookup("2092-02-25 23:59:59", "001-first")
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payment_records WHERE id LIKE ?`, prefix+"%").Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatal("synthetic records persisted after rollback")
	}
}
