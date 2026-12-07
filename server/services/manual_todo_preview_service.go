package services

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// An explicit, one-off preview uses the normal card builder and bot/account
// binding. It never consumes a scheduled notification or advances recurrence.
func SendManualTodoPreviewForOwner(id, owner string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		return err
	}
	reminder, err := getManualTodoReminder(ctx, db, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if !strings.EqualFold(reminder.OwnerUsername, strings.TrimSpace(owner)) {
		return fmt.Errorf("待办不属于指定用户，已阻止发送")
	}
	if reminder.Status != acceptanceTodoStatusPending {
		return fmt.Errorf("只能试发未完成待办")
	}
	openID := resolveExactFeishuOpenID(owner)
	if openID == "" {
		return fmt.Errorf("指定用户未绑定飞书账号")
	}
	reminder.DueAt = reminder.DueAt.In(acceptanceTodoLocation())
	return sendFeishuOpenIDInteractiveCard(openID, BuildManualTodoReminderCard(reminder))
}
