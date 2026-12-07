package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRecurringManualCalendar(t *testing.T) {
	loc := acceptanceTodoLocation()
	parse := func(v string) time.Time {
		d, e := time.ParseInLocation("2006-01-02 15:04:05", v, loc)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	for _, s := range []struct {
		kind                string
		day                 int
		anchor, after, want string
	}{
		{"daily", 0, "2026-11-12 10:00:00", "2026-11-12 09:59:59", "2026-11-12 10:00:00"},
		{"daily", 0, "2026-11-12 10:00:00", "2026-11-12 10:00:00", "2026-11-13 10:00:00"},
		{"daily", 0, "2026-11-12 10:00:00", "2026-11-20 18:00:00", "2026-11-21 10:00:00"},
		{"weekly", 1, "2026-11-12 10:00:00", "2026-11-12 09:00:00", "2026-11-16 10:00:00"},
		{"weekly", 7, "2026-11-12 10:00:00", "2026-11-15 10:00:00", "2026-11-22 10:00:00"},
		{"monthly", 31, "2026-01-31 10:00:00", "2026-01-31 10:00:00", "2026-02-28 10:00:00"},
		{"monthly", 31, "2026-01-31 10:00:00", "2026-02-28 10:00:00", "2026-03-31 10:00:00"},
		{"monthly", 31, "2028-01-31 10:00:00", "2028-01-31 10:00:00", "2028-02-29 10:00:00"},
		{"monthly", 1, "2026-12-01 00:00:00", "2026-12-01 00:00:00", "2027-01-01 00:00:00"},
	} {
		got := nextManualOccurrence(parse(s.anchor), s.kind, s.day, parse(s.after))
		if !got.Equal(parse(s.want)) {
			t.Fatalf("%s day %d after %s: got %s want %s", s.kind, s.day, s.after, got, s.want)
		}
	}
	anchor := parse("2026-11-12 10:00:00")
	if got := nextManualOccurrence(anchor, "daily", 0, anchor.Add(-time.Nanosecond)); !got.Equal(anchor) {
		t.Fatal("first occurrence should include the start instant")
	}
	for month := 1; month <= 12; month++ {
		after := time.Date(2028, time.Month(month), 1, 0, 0, 0, 0, loc)
		got := nextManualOccurrence(anchor, "monthly", 31, after)
		if got.Month() != after.Month() || got.AddDate(0, 0, 1).Month() == got.Month() {
			t.Fatalf("not last day: %v", got)
		}
	}
}
func TestRecurringManualValidationAndCard(t *testing.T) {
	for _, v := range []struct {
		k string
		d int
	}{{"weekly", 0}, {"weekly", 8}, {"monthly", 0}, {"monthly", 32}, {"unknown", 1}} {
		if validateManualRecurrence(v.k, v.d) == nil {
			t.Fatalf("invalid rule accepted: %v", v)
		}
	}
	for _, v := range []struct {
		k string
		d int
	}{{"once", 0}, {"", 0}, {"daily", 0}, {"weekly", 7}, {"monthly", 31}} {
		if err := validateManualRecurrence(v.k, v.d); err != nil {
			t.Fatal(err)
		}
	}
	reminder := ManualTodoReminder{ScheduleID: "series", RepeatType: "weekly", RepeatDay: 1}
	item := manualTodoToMyTodo(reminder)
	if item.ScheduleID != "series" || item.RepeatType != "weekly" || item.RepeatDay != 1 {
		t.Fatal("recurrence metadata lost")
	}
	b, _ := json.Marshal(BuildManualTodoReminderCard(reminder))
	if !strings.Contains(string(b), "完成本期不影响后续周期") {
		t.Fatal("wrong recurring card instructions")
	}
}

func TestRecurringManualDatabaseUTCRoundTrip(t *testing.T) {
	utc := time.Date(2026, 11, 25, 2, 0, 0, 0, time.UTC)
	local := manualTodoLocalTime(utc)
	if !local.Equal(utc) || local.Hour() != 10 {
		t.Fatalf("UTC instant was reinterpreted: %s", local)
	}
	reminder := ManualTodoReminder{ScheduleID: "series", RepeatType: "monthly", RepeatDay: 25, DueAt: local}
	b, _ := json.Marshal(BuildManualTodoReminderCard(reminder))
	if !strings.Contains(string(b), "2026-11-25 10:00") {
		t.Fatalf("wrong Feishu display: %s", b)
	}
	item := manualTodoToMyTodo(reminder)
	b, _ = json.Marshal(item)
	if !strings.Contains(string(b), "10:00:00+08:00") {
		t.Fatalf("wrong API offset: %s", b)
	}
	after := time.Date(2026, 11, 25, 3, 0, 0, 0, time.UTC)
	next := nextManualOccurrence(manualTodoLocalTime(utc), "monthly", 25, after)
	if next.Hour() != 10 || next.Month() != 12 || next.Day() != 25 {
		t.Fatalf("wrong next cycle: %s", next)
	}
}
