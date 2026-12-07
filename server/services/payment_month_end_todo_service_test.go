package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPaymentMonthEndCalendar(t *testing.T) {
	for _, sample := range []struct {
		date, start, end string
	}{
		{"2026-02-28", "2026-02-25 00:00:00", "2026-03-01 00:00:00"},
		{"2028-02-29", "2028-02-25 00:00:00", "2028-03-01 00:00:00"},
		{"2026-03-31", "2026-03-25 00:00:00", "2026-04-01 00:00:00"},
		{"2026-04-30", "2026-04-25 00:00:00", "2026-05-01 00:00:00"},
		{"2026-12-31", "2026-12-25 00:00:00", "2027-01-01 00:00:00"},
		{"2100-02-28", "2100-02-25 00:00:00", "2100-03-01 00:00:00"},
		{"2000-02-29", "2000-02-25 00:00:00", "2000-03-01 00:00:00"},
	} {
		t.Run(sample.date, func(t *testing.T) {
			now, err := time.ParseInLocation("2006-01-02 15:04:05", sample.date+" 14:00:00", paymentRecordLocation())
			if err != nil {
				t.Fatal(err)
			}
			start, end, due, eligible := paymentMonthEndWindow(now)
			if !eligible || !due.Equal(now) || start.Format("2006-01-02 15:04:05") != sample.start || end.Format("2006-01-02 15:04:05") != sample.end {
				t.Fatalf("incorrect month window: start=%s end=%s due=%s eligible=%v", start, end, due, eligible)
			}
			for _, early := range []time.Time{now.Add(-time.Nanosecond), now.AddDate(0, 0, -1)} {
				if _, _, _, ok := paymentMonthEndWindow(early); ok {
					t.Fatalf("reminder eligible before month end 14:00: %s", early)
				}
			}
			if _, _, _, ok := paymentMonthEndWindow(end.Add(-time.Nanosecond)); !ok {
				t.Fatal("same-day late recovery should still be eligible")
			}
			if _, _, _, ok := paymentMonthEndWindow(end); ok {
				t.Fatal("next month must not generate an old-month reminder")
			}
			_, _, utcDue, ok := paymentMonthEndWindow(now.UTC())
			if !ok || !utcDue.Equal(now) || utcDue.Hour() != 14 {
				t.Fatalf("UTC ticker must preserve Shanghai 14:00: %s", utcDue)
			}
		})
	}
	if _, _, _, ok := paymentMonthEndWindow(time.Time{}); ok {
		t.Fatal("zero time is not a scheduled month end")
	}
}

type paymentMonthEndTestStore struct {
	payments []time.Time
	todos    map[string]ManualTodoReminder
	calls    int
	err      error
	t        *testing.T
}

func (s *paymentMonthEndTestStore) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	for _, required := range []string{"INSERT INTO manual_todo_reminders", "SELECT 1 FROM payment_records", "WHERE payment_time >= ? AND payment_time < ?", "ON DUPLICATE KEY UPDATE id = id"} {
		if !strings.Contains(query, required) {
			s.t.Fatalf("missing SQL safety invariant %q", required)
		}
	}
	if len(args) != 11 || strings.Contains(query, "refund_status") || strings.Contains(query, "corporate_declaration_status") {
		s.t.Fatal("wrong arguments or unexpected payment-status filtering")
	}
	start, err := time.ParseInLocation("2006-01-02 15:04:05", args[9].(string), paymentRecordLocation())
	if err != nil {
		s.t.Fatal(err)
	}
	end, err := time.ParseInLocation("2006-01-02 15:04:05", args[10].(string), paymentRecordLocation())
	if err != nil {
		s.t.Fatal(err)
	}
	match := false
	for _, payment := range s.payments {
		match = match || !payment.Before(start) && payment.Before(end)
	}
	id := args[0].(string)
	if _, exists := s.todos[id]; exists || !match {
		return driver.RowsAffected(0), nil
	}
	s.todos[id] = ManualTodoReminder{
		ID: id, OwnerUsername: args[1].(string), ProjectCode: args[2].(string),
		ProjectName: args[3].(string), EventContent: args[4].(string),
		DueAt: args[5].(time.Time), Status: args[6].(string),
		CreatedAt: args[7].(time.Time), UpdatedAt: args[8].(time.Time),
	}
	return driver.RowsAffected(1), nil
}

func TestPaymentMonthEndQueueBoundariesAndDeduplication(t *testing.T) {
	ctx := context.Background()
	loc := paymentRecordLocation()
	now := time.Date(2026, 11, 30, 14, 0, 0, 0, loc)
	start := time.Date(2026, 11, 25, 0, 0, 0, 0, loc)
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	for _, sample := range []struct {
		name     string
		payments []time.Time
		want     bool
	}{
		{"no payments", nil, false},
		{"before 25th", []time.Time{start.Add(-time.Nanosecond)}, false},
		{"25th inclusive", []time.Time{start}, true},
		{"month end inclusive", []time.Time{end.Add(-time.Nanosecond)}, true},
		{"next month excluded", []time.Time{end}, false},
		{"last month excluded", []time.Time{start.AddDate(0, -1, 0)}, false},
		{"multiple qualifying payments", []time.Time{start, now}, true},
	} {
		t.Run(sample.name, func(t *testing.T) {
			store := &paymentMonthEndTestStore{payments: sample.payments, todos: map[string]ManualTodoReminder{}, t: t}
			if created, err := queuePaymentMonthEndTodo(ctx, store, now.Add(-time.Second)); err != nil || created || store.calls != 0 {
				t.Fatal("early ticks must not even query the database")
			}
			created, err := queuePaymentMonthEndTodo(ctx, store, now.UTC())
			if err != nil || created != sample.want {
				t.Fatalf("created=%v err=%v want=%v", created, err, sample.want)
			}
			if created, err := queuePaymentMonthEndTodo(ctx, store, now.Add(time.Minute)); err != nil || created {
				t.Fatal("repeated ticks must not create a second todo")
			}
			if sample.want {
				id := buildPaymentMonthEndTodo(now, now).ID
				todo := store.todos[id]
				if todo.OwnerUsername != "minghong" || todo.NotificationCount != 0 || todo.Status != acceptanceTodoStatusPending || !todo.DueAt.Equal(now) {
					t.Fatalf("incorrect initial personal reminder: %#v", todo)
				}
				todo.Status, todo.NotificationCount = acceptanceTodoStatusDone, 1
				store.todos[id] = todo
				queuePaymentMonthEndTodo(ctx, store, now.Add(time.Hour))
				if store.todos[id].Status != acceptanceTodoStatusDone || store.todos[id].NotificationCount != 1 {
					t.Fatal("a later tick must not reopen or renotify a completed todo")
				}
			}
		})
	}
}

func TestPaymentMonthEndLateEntryAndDatabaseFailure(t *testing.T) {
	now := time.Date(2026, 11, 30, 14, 0, 0, 0, paymentRecordLocation())
	store := &paymentMonthEndTestStore{todos: map[string]ManualTodoReminder{}, t: t}
	ctx := context.Background()
	if created, err := queuePaymentMonthEndTodo(ctx, store, now); err != nil || created {
		t.Fatal("empty month must not create a todo")
	}
	store.payments = []time.Time{now}
	if created, err := queuePaymentMonthEndTodo(ctx, store, now.Add(time.Hour)); err != nil || !created {
		t.Fatal("a qualifying late entry should be caught the same day")
	}
	want := errors.New("payment database unavailable")
	store.err = want
	if created, err := queuePaymentMonthEndTodo(ctx, store, now); created || !errors.Is(err, want) {
		t.Fatalf("database error must not be mistaken for no payments: %v", err)
	}
}

func TestPaymentMonthEndCardAndMonthIdentity(t *testing.T) {
	november := time.Date(2026, 11, 30, 14, 0, 0, 0, paymentRecordLocation())
	todo := buildPaymentMonthEndTodo(november, november)
	if todo.ID != buildPaymentMonthEndTodo(november.UTC(), november.Add(time.Hour)).ID {
		t.Fatal("monthly key must survive timezone differences and restart times")
	}
	for _, next := range []time.Time{november.AddDate(0, 1, 0), november.AddDate(1, 0, 0)} {
		if todo.ID == buildPaymentMonthEndTodo(next, next).ID {
			t.Fatal("different months/years must not share a reminder key")
		}
	}
	card, err := json.Marshal(BuildManualTodoReminderCard(todo))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"补充2026年11月的对公支付申报", "2026-11-30 14:00", "支付记录", "/my-todos", "仅发送一次"} {
		if !strings.Contains(string(card), required) {
			t.Fatalf("card missing %q", required)
		}
	}
}
