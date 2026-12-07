package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"sort"
	"sync"
	"time"
)

type ControlCommand struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}
type ControlResult struct {
	ID    string          `json:"id"`
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}
type commandSlot struct {
	command ControlCommand
	result  chan ControlResult
	created time.Time
}
type workerControl struct {
	mu      sync.Mutex
	pending map[string]*commandSlot
}

func (w *workerControl) commands() []ControlCommand {
	w.mu.Lock()
	defer w.mu.Unlock()
	slots := []*commandSlot{}
	for _, slot := range w.pending {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].created.Before(slots[j].created) })
	if len(slots) == 0 {
		return []ControlCommand{}
	}
	return []ControlCommand{slots[0].command}
}
func (w *workerControl) resolve(result ControlResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if slot := w.pending[result.ID]; slot != nil {
		select {
		case slot.result <- result:
		default:
		}
	}
}
func (r *Runtime) Control(ctx context.Context, id, kind string, payload any) (json.RawMessage, error) {
	if r.revoked.Load() {
		return nil, ErrAuthority
	}
	switch kind {
	case "request.send", "request.replay", "breakpoint.resume", "breakpoint.abort", "breakpoint.list", "expert.inspect", "native.refresh":
	default:
		return nil, fmt.Errorf("不支持的调试命令")
	}
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) > 32*1024 {
		return nil, fmt.Errorf("调试参数最多32 KiB")
	}
	r.mu.Lock()
	worker := r.workers[id]
	r.mu.Unlock()
	if worker == nil {
		return nil, ErrConflict
	}
	slot := &commandSlot{command: ControlCommand{ID: uuid.NewString(), Kind: kind, Payload: raw}, result: make(chan ControlResult, 1), created: time.Now()}
	worker.control.mu.Lock()
	if len(worker.control.pending) >= 16 {
		worker.control.mu.Unlock()
		return nil, ErrQuota
	}
	worker.control.pending[slot.command.ID] = slot
	worker.control.mu.Unlock()
	defer func() {
		worker.control.mu.Lock()
		delete(worker.control.pending, slot.command.ID)
		worker.control.mu.Unlock()
	}()
	select {
	case result := <-slot.result:
		if !result.OK {
			if result.Error == "stale_breakpoint" {
				return nil, fmt.Errorf("断点已过期或已处理；原请求可能已按策略放行或中止，请检查流量记录")
			}
			return nil, fmt.Errorf("调试操作未执行：%s", result.Error)
		}
		return result.Data, nil
	case <-worker.done:
		return nil, fmt.Errorf("代理已停止；操作结果可能未知，请先检查流量记录")
	case <-ctx.Done():
		return nil, fmt.Errorf("等待操作结果超时；不要自动重复发送，请先检查流量记录")
	}
}
