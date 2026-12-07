package services

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"sync"
	"testcenter-server/internal/capture"
	"time"
)

// Per-session leases protect downloads/writes without blocking other users'
// sessions. Empty entries are removed, so arbitrary URLs cannot grow the map.
type captureGateEntry struct {
	lock sync.RWMutex
	refs int
}

var captureLifecycleGates = struct {
	sync.Mutex
	items map[string]*captureGateEntry
}{items: map[string]*captureGateEntry{}}

func captureGateLease(id string) (*sync.RWMutex, func()) {
	captureLifecycleGates.Lock()
	item := captureLifecycleGates.items[id]
	if item == nil {
		item = &captureGateEntry{}
		captureLifecycleGates.items[id] = item
	}
	item.refs++
	captureLifecycleGates.Unlock()
	return &item.lock, func() {
		captureLifecycleGates.Lock()
		defer captureLifecycleGates.Unlock()
		item.refs--
		if item.refs == 0 {
			delete(captureLifecycleGates.items, id)
		}
	}
}

func captureLifecycleMiddleware(c *gin.Context) {
	parsed, err := uuid.Parse(c.Param("session"))
	if err != nil {
		c.Next()
		return
	}
	gate, release := captureGateLease(parsed.String())
	defer release()
	if c.Request.Method == "DELETE" {
		if !gate.TryLock() {
			c.AbortWithStatusJSON(409, gin.H{"error": "抓包读取、下载或检查正在进行，请稍后重试回收"})
			return
		}
		defer gate.Unlock()
	} else {
		if !gate.TryRLock() {
			c.AbortWithStatusJSON(409, gin.H{"error": "抓包会话正在回收，请稍后重试"})
			return
		}
		defer gate.RUnlock()
	}
	c.Next()
}
func RegisterCaptureLifecycleRoutes(group *gin.RouterGroup) {
	group.GET("/sessions/:session/storage", captureOwnedHandler(func(c *gin.Context, _ *User, r *capture.Runtime, s capture.Session) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		value, err := r.StorageUsage(ctx, s)
		if err != nil {
			c.JSON(409, gin.H{"error": "占用检查未完成；目录、存储或数据库不可读取，请稍后重试"})
			return
		}
		c.JSON(200, value)
	}))
	group.POST("/sessions/:session/verify-archive", captureOwnedHandler(func(c *gin.Context, _ *User, r *capture.Runtime, s capture.Session) {
		var input struct {
			Name string `json:"name"`
		}
		if !captureDecode(c, &input, 1024) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		value, err := r.VerifyArchive(ctx, s, input.Name)
		if err != nil {
			c.JSON(409, gin.H{"error": "归档校验未通过：会话须已结束，归档须完整可解析且在资源预算内；请检查归档或稍后重试"})
			return
		}
		c.JSON(200, value)
	}))
	group.DELETE("/sessions/:session", captureOwnedHandler(func(c *gin.Context, _ *User, r *capture.Runtime, s capture.Session) {
		var input struct {
			Confirm string `json:"confirm_session_id"`
		}
		if !captureDecode(c, &input, 1024) {
			return
		}
		if input.Confirm != s.ID {
			c.JSON(400, gin.H{"error": "请再次确认要回收的会话"})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
		defer cancel()
		if err := r.Delete(ctx, s); err != nil {
			c.JSON(409, gin.H{"error": "删除未完成：运行中/停止中的会话请先停止；若为异常状态可稍后重试"})
			return
		}
		c.JSON(200, gin.H{"reclaimed": true, "session_id": s.ID, "audit_retained": true})
	}))
}
