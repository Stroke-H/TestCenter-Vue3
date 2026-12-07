package services

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testcenter-server/internal/capture"
	"time"
	"unicode/utf8"
)

func captureOwnedHandler(action func(*gin.Context, *User, *capture.Runtime, capture.Session)) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		runtime, ok := captureBackend(c)
		if !ok {
			return
		}
		session, ok := captureOwned(c, user, runtime)
		if !ok {
			return
		}
		action(c, user, runtime, session)
	}
}
func captureDecode(c *gin.Context, target any, limit int64) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		c.JSON(400, gin.H{"error": "配置格式不正确或超出大小限制"})
		return false
	}
	return true
}
func RegisterCaptureDebugRoutes(group *gin.RouterGroup) {
	group.POST("/sessions/:session/script/preview", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		if s.Kind != capture.Interactive || r.Container == nil {
			c.JSON(409, gin.H{"error": "仅容器交互会话可使用脚本沙箱"})
			return
		}
		var input json.RawMessage
		if !captureDecode(c, &input, 196608) {
			return
		}
		result, err := r.RunScript(c.Request.Context(), input)
		if err != nil {
			c.JSON(422, gin.H{"error": err.Error()})
			return
		}
		if err = r.Store.Audit(c.Request.Context(), s.ID, user.ID, "script.preview"); err != nil {
			captureError(c, err)
			return
		}
		c.Data(200, "application/json", result)
	}))
	group.GET("/sessions/:session/mobile-guide", captureOwnedHandler(captureMobileGuide))
	group.GET("/sessions/:session/certificate.cer", captureDeviceCertificateHandler(captureActiveDeviceCertificate))
	group.POST("/imports/har", func(c *gin.Context) {
		user, ok := captureAccess(c, "")
		if !ok {
			return
		}
		runtime, ok := captureBackend(c)
		if !ok {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, capture.MaxHARImport+65536)
		if c.Request.ParseMultipartForm(capture.MaxHARImport+65536) != nil {
			c.JSON(400, gin.H{"error": "HAR上传格式错误或超过8MiB"})
			return
		}
		defer c.Request.MultipartForm.RemoveAll()
		file, _, err := c.Request.FormFile("file")
		if err != nil {
			c.JSON(400, gin.H{"error": "请选择HAR文件"})
			return
		}
		defer file.Close()
		ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
		defer cancel()
		value, err := runtime.ImportHAR(ctx, user.ID, c.PostForm("import_id"), c.PostForm("name"), file)
		if err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(201, value)
	})
	group.POST("/sessions/:session/native/open", captureOwnedHandler(captureNativeOpen))
	group.GET("/sessions/:session/expert", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
		defer cancel()
		raw, err := r.Inspect(ctx, s, c.Query("flow_id"))
		if err != nil {
			c.JSON(409, gin.H{"error": "原生检查暂不可用（仅支持当前采集进程）：" + err.Error()})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(200, "application/json", raw)
	}))
	group.POST("/sessions/:session/assets", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, capture.MaxMockBytes+65536)
		if err := c.Request.ParseMultipartForm(capture.MaxMockBytes + 65536); err != nil {
			c.JSON(400, gin.H{"error": "Mock文件上传格式错误或超过1 MiB"})
			return
		}
		defer c.Request.MultipartForm.RemoveAll()
		file, header, err := c.Request.FormFile("file")
		if err != nil {
			c.JSON(400, gin.H{"error": "请选择Mock文件"})
			return
		}
		defer file.Close()
		contentType := c.PostForm("content_type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		asset, err := r.UploadAsset(c.Request.Context(), s, header.Filename, contentType, file)
		if err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, asset)
	}))
	group.GET("/sessions/:session/rules/versions", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		items, err := r.Store.RuleHistory(c.Request.Context(), s.ID, user.ID)
		if err != nil {
			captureError(c, err)
			return
		}
		c.JSON(200, gin.H{"items": items})
	}))
	group.GET("/sessions/:session/rules/versions/:revision", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		revision, err := strconv.ParseUint(c.Param("revision"), 10, 64)
		if err != nil || revision == 0 {
			c.JSON(400, gin.H{"error": "配置版本号不合法"})
			return
		}
		doc, err := r.Store.RuleVersion(c.Request.Context(), s.ID, user.ID, revision)
		if err != nil {
			captureError(c, err)
			return
		}
		c.JSON(200, doc)
	}))
	group.GET("/sessions/:session/rules", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		doc, err := r.Store.Rules(c.Request.Context(), s.ID, user.ID)
		if err != nil {
			captureError(c, err)
			return
		}
		c.JSON(200, doc)
	}))
	group.PUT("/sessions/:session/rules", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		var doc capture.RuleDocument
		if !captureDecode(c, &doc, capture.MaxRuleDocument) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		if s.State != "draft" {
			c.JSON(409, gin.H{"error": "运行和历史会话的规则只读，请复制为新会话修改"})
			return
		}
		if err := r.ValidateNativeRules(ctx, doc); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		result, err := r.SaveConfiguration(ctx, s, doc)
		if err != nil {
			if errors.Is(err, capture.ErrConflict) || errors.Is(err, capture.ErrQuota) {
				captureError(c, err)
			} else {
				c.JSON(400, gin.H{"error": "规则保存失败，请重新载入后检查配置"})
			}
			return
		}
		c.JSON(200, result)
	}))
	group.POST("/sessions/:session/clone", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		var input struct {
			Name string `json:"name"`
		}
		if !captureDecode(c, &input, 4096) {
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" {
			name := []rune(s.Name)
			if len(name) > 52 {
				name = name[:52]
			}
			input.Name = string(name) + " · 副本"
		}
		if utf8.RuneCountInString(input.Name) > 60 {
			c.JSON(400, gin.H{"error": "名称最多60字"})
			return
		}
		target := capture.Session{ID: uuid.NewString(), OwnerID: user.ID, Name: input.Name, Kind: s.Kind, ListenHost: s.ListenHost, SourceSessionID: s.ID}
		if err := r.CloneSession(c.Request.Context(), target); err != nil {
			captureError(c, err)
			return
		}
		result, err := r.Store.Session(c.Request.Context(), target.ID, user.ID)
		if err != nil {
			captureError(c, err)
			return
		}
		c.JSON(201, result)
	}))
	group.GET("/sessions/:session/breakpoints", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		if !r.IsActive(s.ID) {
			c.JSON(200, gin.H{"items": []any{}})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
		defer cancel()
		raw, err := r.Control(ctx, s.ID, "breakpoint.list", map[string]any{})
		if err != nil {
			c.JSON(409, gin.H{"error": err.Error()})
			return
		}
		c.Data(200, "application/json", raw)
	}))
	group.POST("/sessions/:session/control", captureOwnedHandler(func(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
		var input struct {
			Kind    string          `json:"kind"`
			Payload json.RawMessage `json:"payload"`
		}
		if !captureDecode(c, &input, 32768) {
			return
		}
		if input.Kind != "request.send" && input.Kind != "request.replay" && input.Kind != "breakpoint.resume" && input.Kind != "breakpoint.abort" {
			c.JSON(400, gin.H{"error": "不支持的调试操作"})
			return
		}
		if len(input.Payload) == 0 || input.Payload[0] != '{' {
			c.JSON(400, gin.H{"error": "调试参数必须为对象"})
			return
		}
		if err := r.Store.Audit(c.Request.Context(), s.ID, user.ID, "debug."+input.Kind); err != nil {
			captureError(c, err)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		raw, err := r.Control(ctx, s.ID, input.Kind, input.Payload)
		if err != nil {
			c.JSON(409, gin.H{"error": err.Error()})
			return
		}
		c.Data(200, "application/json", raw)
	}))
}
