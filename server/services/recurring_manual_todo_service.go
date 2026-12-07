package services

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"strings"
	"sync"
	"time"
)

var manualRecurrenceSchemaMu sync.Mutex

// The MySQL driver stores/reads instants in UTC; convert, never reinterpret the
// clock fields as if an already-UTC value were a local wall-clock DATETIME.
func manualTodoLocalTime(value time.Time) time.Time { return value.In(acceptanceTodoLocation()) }

func ensureManualRecurrenceSchema(ctx context.Context, db *sql.DB) error {
	manualRecurrenceSchemaMu.Lock()
	defer manualRecurrenceSchemaMu.Unlock()
	for _, query := range []string{
		`CREATE TABLE IF NOT EXISTS manual_todo_schedules (
 id VARCHAR(64) PRIMARY KEY, owner_username VARCHAR(128) NOT NULL,
 project_code VARCHAR(128) NOT NULL, project_name VARCHAR(255) NOT NULL, event_content TEXT NOT NULL,
 repeat_type VARCHAR(16) NOT NULL, repeat_day INT NOT NULL, next_due_at DATETIME NOT NULL,
 enabled TINYINT NOT NULL DEFAULT 1, created_at DATETIME NOT NULL,
 INDEX idx_manual_schedule_due(enabled,next_due_at)) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS manual_todo_occurrences (
 todo_id VARCHAR(64) PRIMARY KEY, schedule_id VARCHAR(64) NOT NULL,
 INDEX idx_manual_occurrence_schedule(schedule_id)) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func validateManualRecurrence(kind string, day int) error {
	switch kind {
	case "", "once", "daily":
		return nil
	case "weekly":
		if day >= 1 && day <= 7 {
			return nil
		}
	case "monthly":
		if day >= 1 && day <= 31 {
			return nil
		}
	}
	return fmt.Errorf("重复周期无效：每周请选择周一至周日，每月请选择1至31日")
}

// Return the first scheduled instant strictly after 'after'. Calendar arithmetic
// preserves the selected clock time; a short month clamps to its final day.
func nextManualOccurrence(anchor time.Time, kind string, day int, after time.Time) time.Time {
	loc := acceptanceTodoLocation()
	anchor = anchor.In(loc)
	after = after.In(loc)
	if kind == "monthly" {
		month := time.Date(after.Year(), after.Month(), 1, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, loc)
		for i := 0; i < 3; i++ {
			last := time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, loc).Day()
			d := day
			if d > last {
				d = last
			}
			candidate := time.Date(month.Year(), month.Month(), d, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, loc)
			if candidate.After(after) {
				return candidate
			}
			month = month.AddDate(0, 1, 0)
		}
	}
	candidate := time.Date(after.Year(), after.Month(), after.Day(), anchor.Hour(), anchor.Minute(), anchor.Second(), 0, loc)
	for i := 0; i < 8; i++ {
		weekday := int(candidate.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		if candidate.After(after) && (kind == "daily" || kind == "weekly" && weekday == day) {
			return candidate
		}
		candidate = candidate.AddDate(0, 0, 1)
	}
	return time.Time{}
}

type manualTodoSchedule struct {
	ID, Owner, ProjectCode, ProjectName, Content, Kind string
	Day                                                int
	Next                                               time.Time
}

func insertManualOccurrence(ctx context.Context, tx *sql.Tx, s manualTodoSchedule, due, now time.Time) (ManualTodoReminder, error) {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(s.ID+"/"+due.Format("2006-01-02 15:04:05"))).String()
	reminder := ManualTodoReminder{ID: id, OwnerUsername: s.Owner, ProjectCode: s.ProjectCode, ProjectName: s.ProjectName, EventContent: s.Content, DueAt: due, Status: acceptanceTodoStatusPending, CreatedAt: now, UpdatedAt: now, ScheduleID: s.ID, RepeatType: s.Kind, RepeatDay: s.Day}
	_, err := tx.ExecContext(ctx, `INSERT IGNORE INTO manual_todo_reminders(id,owner_username,project_code,project_name,event_content,due_at,status,recipient_open_id,notification_count,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'',0,?,?)`, id, s.Owner, s.ProjectCode, s.ProjectName, s.Content, due, acceptanceTodoStatusPending, now, now)
	if err != nil {
		return reminder, err
	}
	_, err = tx.ExecContext(ctx, `INSERT IGNORE INTO manual_todo_occurrences(todo_id,schedule_id) VALUES(?,?)`, id, s.ID)
	return reminder, err
}

func createRecurringManualTodo(owner string, request CreateManualTodoRequest, code, name string, start, now time.Time) (ManualTodoReminder, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return ManualTodoReminder{}, err
	}
	first := nextManualOccurrence(start, request.RepeatType, request.RepeatDay, start.Add(-time.Nanosecond))
	s := manualTodoSchedule{ID: uuid.NewString(), Owner: owner, ProjectCode: code, ProjectName: name, Content: strings.TrimSpace(request.EventContent), Kind: request.RepeatType, Day: request.RepeatDay, Next: first}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ManualTodoReminder{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO manual_todo_schedules(id,owner_username,project_code,project_name,event_content,repeat_type,repeat_day,next_due_at,enabled,created_at) VALUES(?,?,?,?,?,?,?,?,1,?)`, s.ID, s.Owner, s.ProjectCode, s.ProjectName, s.Content, s.Kind, s.Day, first, now)
	if err != nil {
		return ManualTodoReminder{}, err
	}
	item, err := insertManualOccurrence(ctx, tx, s, first, now)
	if err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func advanceManualTodoSchedules(now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM manual_todo_schedules WHERE enabled=1 AND next_due_at<=? ORDER BY next_due_at LIMIT 100`, now.In(acceptanceTodoLocation()))
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = advanceOneManualSchedule(ctx, db, id, now.In(acceptanceTodoLocation())); err != nil {
			return err
		}
	}
	return nil
}
func advanceOneManualSchedule(ctx context.Context, db *sql.DB, id string, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var s manualTodoSchedule
	err = tx.QueryRowContext(ctx, `SELECT id,owner_username,project_code,project_name,event_content,repeat_type,repeat_day,next_due_at FROM manual_todo_schedules WHERE id=? AND enabled=1 FOR UPDATE`, id).Scan(&s.ID, &s.Owner, &s.ProjectCode, &s.ProjectName, &s.Content, &s.Kind, &s.Day, &s.Next)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	s.Next = manualTodoLocalTime(s.Next)
	if s.Next.After(now) {
		return nil
	}
	if err = validateManualRecurrence(s.Kind, s.Day); err != nil {
		return err
	}
	next := nextManualOccurrence(s.Next, s.Kind, s.Day, now)
	// Only keep the next future occurrence. Downtime does not flood the user with
	// all missed periods; the previously created, unnotified occurrence catches up.
	if _, err = insertManualOccurrence(ctx, tx, s, next, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manual_todo_schedules SET next_due_at=? WHERE id=?`, next, id); err != nil {
		return err
	}
	return tx.Commit()
}

func enrichManualRecurrence(ctx context.Context, db *sql.DB, item *ManualTodoReminder) error {
	err := db.QueryRowContext(ctx, `SELECT s.id,s.repeat_type,s.repeat_day FROM manual_todo_occurrences o JOIN manual_todo_schedules s ON s.id=o.schedule_id WHERE o.todo_id=?`, item.ID).Scan(&item.ScheduleID, &item.RepeatType, &item.RepeatDay)
	if err == sql.ErrNoRows {
		return nil
	}
	if err == nil {
		item.DueAt = manualTodoLocalTime(item.DueAt)
	}
	return err
}

// Completing a future occurrence early must not hide the entire active series.
// Keep a next occurrence available, without generating it twice on the next tick.
func ensureNextManualOccurrence(ctx context.Context, tx *sql.Tx, item ManualTodoReminder, now time.Time) error {
	if item.ScheduleID == "" {
		return nil
	}
	var s manualTodoSchedule
	err := tx.QueryRowContext(ctx, `SELECT id,owner_username,project_code,project_name,event_content,repeat_type,repeat_day,next_due_at FROM manual_todo_schedules WHERE id=? AND enabled=1 FOR UPDATE`, item.ScheduleID).Scan(&s.ID, &s.Owner, &s.ProjectCode, &s.ProjectName, &s.Content, &s.Kind, &s.Day, &s.Next)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	s.Next = manualTodoLocalTime(s.Next)
	due := manualTodoLocalTime(item.DueAt)
	if s.Next.After(due) {
		return nil
	}
	after := now
	if due.After(after) {
		after = due
	}
	next := nextManualOccurrence(s.Next, s.Kind, s.Day, after)
	if _, err = insertManualOccurrence(ctx, tx, s, next, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE manual_todo_schedules SET next_due_at=? WHERE id=?`, next, s.ID)
	return err
}

func StopMyManualTodoScheduleHandler(c *gin.Context) {
	user, err := CurrentUserFromRequest(c)
	if err != nil {
		c.JSON(401, gin.H{"error": "请先登录"})
		return
	}
	if err = ensureManualTodoReminderTable(); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM manual_todo_schedules WHERE id=? AND LOWER(owner_username)=LOWER(?) FOR UPDATE`, c.Param("id"), user.Username).Scan(&id)
	if err != nil {
		c.JSON(404, gin.H{"error": "重复任务不存在或不属于当前用户"})
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manual_todo_schedules SET enabled=0 WHERE id=?`, id); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manual_todo_reminders r JOIN manual_todo_occurrences o ON o.todo_id=r.id SET r.status='cancelled',r.updated_at=? WHERE o.schedule_id=? AND r.status='pending'`, time.Now().In(acceptanceTodoLocation()), id); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	if err = tx.Commit(); err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已停止重复任务，未完成条目已取消"})
}
