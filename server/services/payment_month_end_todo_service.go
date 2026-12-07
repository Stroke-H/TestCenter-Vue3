package services

import (
	"context"
	"fmt"
	"log"
	"time"
)

const paymentMonthEndTodoOwner = "minghong"

// Payment dates use the same Shanghai wall-clock convention as the payment
// list filters. The interval is [the 25th, next month), including short months.
func paymentMonthEndWindow(now time.Time) (start, end, due time.Time, eligible bool) {
	if now.IsZero() {
		return
	}
	loc := paymentRecordLocation()
	local := now.In(loc)
	end = time.Date(local.Year(), local.Month()+1, 1, 0, 0, 0, 0, loc)
	lastDay := end.AddDate(0, 0, -1)
	due = time.Date(lastDay.Year(), lastDay.Month(), lastDay.Day(), 14, 0, 0, 0, loc)
	start = time.Date(local.Year(), local.Month(), 25, 0, 0, 0, 0, loc)
	eligible = !local.Before(due) && local.Before(end)
	return
}

func buildPaymentMonthEndTodo(due, now time.Time) ManualTodoReminder {
	due = due.In(paymentRecordLocation())
	return ManualTodoReminder{
		ID:            "payment-month-end:" + paymentMonthEndTodoOwner + ":" + due.Format("2006-01"),
		OwnerUsername: paymentMonthEndTodoOwner,
		ProjectCode:   "PAYMENT",
		ProjectName:   "支付记录",
		EventContent:  fmt.Sprintf("请补充%d年%d月的对公支付申报（当月25日至月末存在支付记录）。", due.Year(), due.Month()),
		DueAt:         due,
		Status:        acceptanceTodoStatusPending,
		CreatedAt:     now.In(paymentRecordLocation()),
		UpdatedAt:     now.In(paymentRecordLocation()),
	}
}

// Reuse the existing todo primary key as a durable monthly idempotency key.
// One statement checks payment existence and inserts at most one todo; an
// existing pending, sent, or completed item is never reset by a later tick.
func queuePaymentMonthEndTodo(ctx context.Context, executor todoStateExecutor, now time.Time) (bool, error) {
	start, end, due, eligible := paymentMonthEndWindow(now)
	if !eligible {
		return false, nil
	}
	todo := buildPaymentMonthEndTodo(due, now)
	result, err := executor.ExecContext(ctx, `
		INSERT INTO manual_todo_reminders (
			id, owner_username, project_code, project_name, event_content, due_at,
			status, recipient_open_id, notification_count, created_at, updated_at
		)
		SELECT ?, ?, ?, ?, ?, ?, ?, '', 0, ?, ?
		WHERE EXISTS (
			SELECT 1 FROM payment_records
			WHERE payment_time >= ? AND payment_time < ?
		)
		ON DUPLICATE KEY UPDATE id = id
	`, todo.ID, todo.OwnerUsername, todo.ProjectCode, todo.ProjectName, todo.EventContent,
		todo.DueAt, todo.Status, todo.CreatedAt, todo.UpdatedAt,
		start.Format("2006-01-02 15:04:05"), end.Format("2006-01-02 15:04:05"))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func runPaymentMonthEndTodoCheck(now time.Time) error {
	if _, _, _, eligible := paymentMonthEndWindow(now); !eligible {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return err
	}
	created, err := queuePaymentMonthEndTodo(ctx, db, now)
	if err == nil && created {
		log.Printf("[PaymentMonthEndTodo] queued %s corporate declaration reminder", now.In(paymentRecordLocation()).Format("2006-01"))
	}
	return err
}
