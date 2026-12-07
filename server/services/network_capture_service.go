package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testcenter-server/internal/capture"
	"time"
	"unicode/utf8"
)

var captureModule struct {
	sync.Mutex
	runtime *capture.Runtime
	lease   *sql.Conn
}

func captureOriginAllowed(origin, requestHost string) bool {
	if origin == "" {
		return true
	}
	actual, err := url.Parse(origin)
	if err != nil || actual.User != nil || actual.RawQuery != "" || actual.Path != "" || (actual.Scheme != "http" && actual.Scheme != "https") {
		return false
	}
	expected, err := url.Parse(PlatformFrontendURL(""))
	if err == nil && actual.Scheme == expected.Scheme && actual.Host == expected.Host {
		return true
	}
	if actual.Scheme == "http" && actual.Host == "strokeh.local:5173" {
		return true
	}
	frontendPort := "5173"
	if expected != nil && expected.Port() != "" {
		frontendPort = expected.Port()
	}
	if actual.Scheme == "http" && actual.Port() == frontendPort && isLocalPlatformLANIP(actual.Hostname()) {
		return true
	}
	// Preserve direct LAN-IP/local development access without accepting arbitrary
	// credentialed CORS origins. Never derive a user-facing backend URL here.
	backend, err := url.Parse("//" + requestHost)
	if err != nil || actual.Hostname() != backend.Hostname() {
		return false
	}
	ip := net.ParseIP(actual.Hostname())
	private := actual.Hostname() == "localhost" || (ip != nil && (ip.IsPrivate() || ip.IsLoopback()))
	return private && actual.Port() == frontendPort
}

func captureRoot() string {
	cwd, _ := os.Getwd()
	if filepath.Base(cwd) == "services" {
		return filepath.Dir(filepath.Dir(cwd))
	}
	if filepath.Base(cwd) == "server" {
		return filepath.Dir(cwd)
	}
	return cwd
}
func captureAccess(c *gin.Context, _ string) (*User, bool) {
	user, ok := getCurrentPermissionUser(c)
	if !ok {
		return nil, false
	}
	{
		if !captureOriginAllowed(c.GetHeader("Origin"), c.Request.Host) {
			c.JSON(403, gin.H{"error": "抓包操作来源不受信任，请从平台固定地址访问"})
			return nil, false
		}
	}
	return user, true
}
func captureBackend(c *gin.Context) (*capture.Runtime, bool) {
	captureModule.Lock()
	defer captureModule.Unlock()
	if captureModule.runtime != nil {
		if captureModule.runtime.CheckAuthority() != nil {
			c.JSON(503, gin.H{"error": "抓包控制租约已断开，请重启后端恢复；现有代理将自行退出"})
			return nil, false
		}
		return captureModule.runtime, true
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		c.JSON(503, gin.H{"error": "抓包数据库暂不可用"})
		return nil, false
	}
	// One backend may own capture workers for this database. Never adopt/kill a
	// PID from a previous process, and don't disrupt another live backend.
	conn, err := db.Conn(ctx)
	if err != nil {
		c.JSON(503, gin.H{"error": "抓包存储不可用"})
		return nil, false
	}
	var locked int
	err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT(DATABASE(),'.capture-runtime'),0)").Scan(&locked)
	if err != nil || locked != 1 {
		conn.Close()
		c.JSON(503, gin.H{"error": "已有其他后端管理抓包服务"})
		return nil, false
	}
	store := capture.Store{DB: db}
	if err = store.Recover(ctx); err != nil {
		conn.ExecContext(ctx, "SELECT RELEASE_LOCK(CONCAT(DATABASE(),'.capture-runtime'))")
		conn.Close()
		c.JSON(503, gin.H{"error": "抓包独立表尚未就绪，请执行 capture-migrate"})
		return nil, false
	}
	captureModule.lease = conn
	captureModule.runtime = capture.NewRuntime(captureRoot(), store)
	if container, loadErr := capture.LoadContainerConfig(captureRoot()); loadErr == nil {
		captureModule.runtime.Container = container
	}
	captureModule.runtime.Authority = func(ctx context.Context) error {
		var owns int
		err := conn.QueryRowContext(ctx, "SELECT IS_USED_LOCK(CONCAT(DATABASE(),'.capture-runtime'))=CONNECTION_ID()").Scan(&owns)
		if err != nil || owns != 1 {
			return capture.ErrAuthority
		}
		return nil
	}
	return captureModule.runtime, true
}
func captureError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "抓包数据操作失败"
	switch {
	case errors.Is(err, capture.ErrNotFound):
		status = 404
		message = "会话或流量不存在"
	case errors.Is(err, capture.ErrConflict):
		status = 409
		message = "会话状态已改变，请刷新"
	case errors.Is(err, capture.ErrQuota):
		status = 409
		message = "已达到抓包资源上限（最多两个并发、每人一会话、每人100条历史）"
	case errors.Is(err, context.DeadlineExceeded):
		status = 504
		message = "抓包操作超时"
	}
	c.JSON(status, gin.H{"error": message})
}
func captureOwned(c *gin.Context, user *User, r *capture.Runtime) (capture.Session, bool) {
	id := c.Param("session")
	if _, err := uuid.Parse(id); err != nil {
		c.JSON(400, gin.H{"error": "无效的会话 ID"})
		return capture.Session{}, false
	}
	s, err := r.Store.Session(c.Request.Context(), id, user.ID)
	if err != nil {
		captureError(c, err)
		return s, false
	}
	if s.State == "deleting" && c.Request.Method != "DELETE" && !strings.HasSuffix(c.FullPath(), "/storage") {
		c.JSON(409, gin.H{"error": "此会话回收尚未完成，请在存储管理中重试回收"})
		return s, false
	}
	return s, true
}
func RegisterNetworkCaptureRoutes(api *gin.RouterGroup) {
	group := api.Group("/network-capture")
	group.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	group.Use(captureLifecycleMiddleware)
	RegisterCaptureLifecycleRoutes(group)
	RegisterCaptureDebugRoutes(group)
	group.GET("/status", func(c *gin.Context) {
		if _, ok := captureAccess(c, ""); !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		version, err := r.Version(ctx)
		containerCtx, containerCancel := context.WithTimeout(ctx, 2*time.Second)
		nativeReady := r.ContainerReady(containerCtx)
		containerCancel()
		c.JSON(200, gin.H{
			"mobile_certificate_ready": true,
			"engine":                   "mitmproxy",
			"version":                  version,
			"target_version":           capture.EngineVersion,
			"runtime_ready":            err == nil,
			"max_flows":                capture.MaxFlows,
			"modes":                    []string{"regular"},
			"native_expert_ready":      nativeReady,
			"native_inspection_ready":  true,
			"http_delay_ready":         true,
			"rule_history_ready":       true,
			"file_mock_ready":          true,
			"har_import_ready":         true,
			"script_ready":             r.ScriptReady(ctx),
			"network_profile_ready":    nativeReady,
			"lifecycle_ready":          true,
			"lan_hosts":                PlatformLANAddresses(),
			"configured_lan_host":      platformLANHost(),
			"recommended_lan_host":     RecommendedCaptureLANHost("", c.Request.Host),
		})
	})
	group.GET("/sessions", func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		items, err := r.Store.Sessions(c.Request.Context(), user.ID)
		if err != nil {
			captureError(c, err)
			return
		}
		for i := range items {
			info, e := os.Lstat(filepath.Join(r.SessionDir(items[i].ID), "native-edited.mitm"))
			items[i].EditedArchiveReady = e == nil && info.Mode().IsRegular()
		}
		c.JSON(200, gin.H{"items": items})
	})
	group.POST("/sessions", func(c *gin.Context) {
		user, ok := captureAccess(c, "capture.operate")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var input struct {
			Name     string             `json:"name"`
			DeviceIP string             `json:"device_ip"`
			Kind     capture.WorkerKind `json:"kind"`
		}
		if c.ShouldBindJSON(&input) != nil {
			c.JSON(400, gin.H{"error": "会话配置格式不正确"})
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		if utf8.RuneCountInString(input.Name) > 60 {
			c.JSON(400, gin.H{"error": "会话名称最多60字"})
			return
		}
		if input.Kind != capture.Interactive && input.Kind != capture.Automated {
			c.JSON(400, gin.H{"error": "不支持的引擎模式"})
			return
		}
		host := "127.0.0.1"
		if strings.TrimSpace(input.DeviceIP) != "" {
			ip := net.ParseIP(strings.TrimSpace(input.DeviceIP))
			if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
				c.JSON(400, gin.H{"error": "请输入目标设备的局域网 IPv4 地址"})
				return
			}
			host = ip.String()
		}
		if input.Name == "" {
			stamp := time.Now().Format("01-02 15:04")
			if host != "127.0.0.1" {
				input.Name = fmt.Sprintf("设备 %s · %s", host, stamp)
			} else {
				input.Name = fmt.Sprintf("本机抓包 · %s", stamp)
			}
		}
		s := capture.Session{ID: uuid.NewString(), OwnerID: user.ID, Name: input.Name, ListenHost: host, Kind: input.Kind, State: "draft"}
		captureModule.Lock()
		err := r.Store.Create(c.Request.Context(), s)
		captureModule.Unlock()
		if err != nil {
			captureError(c, err)
			return
		}
		result, _ := r.Store.Session(c.Request.Context(), s.ID, user.ID)
		c.JSON(201, result)
	})
	group.POST("/sessions/:session/start", func(c *gin.Context) {
		user, ok := captureAccess(c, "capture.operate")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		if err := r.Start(ctx, s); err != nil {
			if errors.Is(err, capture.ErrConflict) || errors.Is(err, capture.ErrQuota) {
				captureError(c, err)
			} else {
				c.JSON(409, gin.H{"error": "无法启动抓包：请确认隔离引擎版本、每人并发限制和私有目录权限"})
			}
			return
		}
		c.JSON(200, gin.H{"started": true})
	})
	group.POST("/sessions/:session/restart", func(c *gin.Context) {
		user, ok := captureAccess(c, "capture.operate")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		if err := r.Restart(ctx, s); err != nil {
			if errors.Is(err, capture.ErrConflict) || errors.Is(err, capture.ErrQuota) {
				captureError(c, err)
			} else {
				c.JSON(409, gin.H{"error": "无法重新启动抓包：请确认隔离引擎版本、每人并发限制和私有目录权限"})
			}
			return
		}
		c.JSON(200, gin.H{"started": true})
	})
	group.POST("/sessions/:session/stop", func(c *gin.Context) {
		user, ok := captureAccess(c, "capture.operate")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		if err := r.Stop(s.ID); err != nil {
			captureError(c, err)
			return
		}
		c.JSON(200, gin.H{"stopping": true})
	})
	group.GET("/sessions/:session/flows", func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 || page > 1000 {
			c.JSON(400, gin.H{"error": "无效页码"})
			return
		}
		query := c.Query("q")
		if len(query) > 200 {
			c.JSON(400, gin.H{"error": "搜索词过长"})
			return
		}
		kind := c.Query("kind")
		if kind != "" && !strings.Contains("|http|tcp|udp|dns|unknown|", "|"+kind+"|") {
			c.JSON(400, gin.H{"error": "无效协议"})
			return
		}
		data, err := r.Store.Flows(c.Request.Context(), s.ID, kind, query, page)
		if err != nil {
			captureError(c, err)
			return
		}
		c.JSON(200, data)
	})
	group.GET("/sessions/:session/flows/:flow", func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		data, err := r.Store.Detail(c.Request.Context(), s.ID, c.Param("flow"))
		if err != nil {
			captureError(c, err)
			return
		}
		c.Data(200, "application/json", data)
	})
	group.GET("/sessions/:session/flows/:flow/body", func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		raw, err := r.Store.Detail(c.Request.Context(), s.ID, c.Param("flow"))
		if err != nil {
			captureError(c, err)
			return
		}
		var detail map[string]json.RawMessage
		json.Unmarshal(raw, &detail)
		side := c.Query("side")
		if side != "request" && side != "response" && side != "message" {
			c.JSON(400, gin.H{"error": "无效正文类型"})
			return
		}
		var body capture.BodyRef
		var bodyRaw json.RawMessage
		if side == "message" {
			var messages []json.RawMessage
			json.Unmarshal(detail["messages"], &messages)
			index, e := strconv.Atoi(c.Query("index"))
			if e != nil || index < 0 || index >= len(messages) {
				c.JSON(400, gin.H{"error": "无效消息索引"})
				return
			}
			bodyRaw = messages[index]
		} else {
			bodyRaw = detail[side+"_body"]
		}
		if json.Unmarshal(bodyRaw, &body) != nil || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(body.ArtifactID) {
			c.JSON(200, gin.H{"text": "", "state": "not_recorded"})
			return
		}
		contentEncoding := ""
		if side == "request" || side == "response" {
			var headers []capture.Header
			if json.Unmarshal(detail[side+"_headers"], &headers) == nil {
				for _, h := range headers {
					if strings.EqualFold(h.Name, "Content-Encoding") {
						contentEncoding = h.Value
						break
					}
				}
			}
		}
		var (
			preview    capture.BodyPreview
			previewErr error
		)
		if c.Query("raw") != "1" && contentEncoding != "" {
			preview, previewErr = r.ReadDecodedBodyPreview(c.Request.Context(), s, body, contentEncoding)
		} else {
			preview, previewErr = r.ReadBodyPreview(c.Request.Context(), s, body)
		}
		if errors.Is(previewErr, capture.ErrBodyIntegrity) || errors.Is(previewErr, capture.ErrLegacyBody) {
			c.JSON(409, gin.H{"error": previewErr.Error()})
			return
		}
		if previewErr != nil {
			captureError(c, previewErr)
			return
		}
		c.JSON(200, preview)
	})
	group.GET("/sessions/:session/download", func(c *gin.Context) {
		user, ok := captureAccess(c, "capture.export")
		if !ok {
			return
		}
		r, ok := captureBackend(c)
		if !ok {
			return
		}
		s, ok := captureOwned(c, user, r)
		if !ok {
			return
		}
		kind := c.Query("kind")
		name := "native.mitm"
		download := "capture-" + s.ID + ".mitm"
		if kind == "certificate" {
			name = filepath.Join("conf", "mitmproxy-ca-cert.pem")
			download = "capture-ca-cert.pem"
		} else if kind == "edited" {
			name = "native-edited.mitm"
			download = "capture-edited-" + s.ID + ".mitm"
		} else if kind != "archive" && kind != "har" {
			c.JSON(400, gin.H{"error": "不支持的下载类型"})
			return
		}
		if kind != "certificate" && (s.State == "draft" || s.State == "starting" || s.State == "running" || r.IsActive(s.ID)) {
			c.JSON(409, gin.H{"error": "请先停止会话，确保归档写入完成"})
			return
		}
		path := filepath.Join(r.SessionDir(s.ID), name)
		if kind == "archive" || kind == "edited" || kind == "har" {
			artifact := name
			if kind == "har" {
				artifact = "native.mitm"
			}
			if err := r.EnsureArchive(c.Request.Context(), s.ID, artifact); err != nil {
				c.JSON(409, gin.H{"error": "归档尚未完整回收或不可用"})
				return
			}
		}
		if kind == "har" {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
			defer cancel()
			var e error
			path, e = r.ExportHAR(ctx, s.ID)
			if e != nil {
				c.JSON(409, gin.H{"error": e.Error()})
				return
			}
			download = "capture-" + s.ID + ".har"
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			c.JSON(404, gin.H{"error": "文件尚未生成"})
			return
		}
		if err = r.Store.Audit(c.Request.Context(), s.ID, user.ID, "download."+kind); err != nil {
			captureError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.FileAttachment(path, download)
	})
}
