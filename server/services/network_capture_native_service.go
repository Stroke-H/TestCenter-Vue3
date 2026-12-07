package services

import (
	"context"
	"github.com/gin-gonic/gin"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testcenter-server/internal/capture"
	"time"
)

var captureGateways struct {
	sync.Mutex
	items map[string]*capture.NativeGateway
}

// Existing platform CORS is permissive. New isolated native Origins must never
// receive ambient access to unrelated business APIs via platform cookies.
func CaptureNativeOriginBoundary() gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, value := range []string{c.GetHeader("Origin"), c.GetHeader("Referer")} {
			if value == "" {
				continue
			}
			parsed, err := url.Parse(value)
			if err != nil {
				continue
			}
			port, _ := strconv.Atoi(parsed.Port())
			if capture.IsNativePort(port) {
				c.AbortWithStatusJSON(403, gin.H{"error": "原生抓包页面仅可访问本会话网关"})
				return
			}
		}
		c.Next()
	}
}

func captureNativeOpen(c *gin.Context, user *User, r *capture.Runtime, s capture.Session) {
	// Same existing login population; no roles or new permission keys.
	if _, err := currentUserFromSessionCookie(c); err != nil {
		c.JSON(401, gin.H{"error": "请先使用平台正常登录后打开原生视图"})
		return
	}
	endpoint, err := r.NativeEndpoint(c.Request.Context(), s)
	if err != nil {
		c.JSON(409, gin.H{"error": err.Error()})
		return
	}
	frontend, err := url.Parse(c.GetHeader("Origin"))
	if err != nil || frontend == nil || frontend.Scheme != "http" {
		c.JSON(400, gin.H{"error": "请从局域网HTTP平台页面打开；独立HTTPS原生源尚未配置"})
		return
	}
	host, _, err := net.SplitHostPort(c.Request.Host)
	if err != nil || host != frontend.Hostname() {
		c.JSON(400, gin.H{"error": "平台和后端需使用同一固定主机名或局域网地址"})
		return
	}
	captureGateways.Lock()
	defer captureGateways.Unlock()
	if captureGateways.items == nil {
		captureGateways.items = map[string]*capture.NativeGateway{}
	}
	gateway := captureGateways.items[s.ID]
	if gateway == nil {
		var authMu sync.Mutex
		var checked time.Time
		var cachedToken string
		var valid bool
		authorize := func(req *http.Request) bool {
			if r.CheckAuthority() != nil {
				return false
			}
			cookie, e := req.Cookie(sessionCookieName)
			if e != nil {
				return false
			}
			fingerprint := capture.NativeTokenHash(cookie.Value)
			authMu.Lock()
			defer authMu.Unlock()
			if fingerprint == cachedToken && time.Since(checked) < time.Second {
				return valid
			}
			who, e := currentUserFromSessionCookie(&gin.Context{Request: req})
			valid = e == nil && who.ID == user.ID
			if valid {
				ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
				_, e = r.Store.Session(ctx, s.ID, user.ID)
				cancel()
				valid = e == nil
			}
			cachedToken = fingerprint
			checked = time.Now()
			return valid
		}
		audit := func(req *http.Request) error {
			ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
			defer cancel()
			action := "native." + req.Method
			if strings.HasPrefix(req.URL.Path, "/commands/") {
				action = "native.command"
			} else if req.URL.Path == "/options" {
				action = "native.options"
			} else if req.URL.Path == "/clear" {
				action = "native.clear"
			} else if strings.HasPrefix(req.URL.Path, "/flows/") {
				action = "native.flow." + req.Method
			}
			return r.Store.Audit(ctx, s.ID, user.ID, action)
		}
		afterWrite := func(ctx context.Context, flow string) error {
			_, e := r.Control(ctx, s.ID, "native.refresh", map[string]string{"flow_id": flow})
			return e
		}
		gateway, err = capture.NewNativeGateway(capture.GatewayConfig{SessionID: s.ID, PublicHost: host, FrontendOrigin: frontend.String(), Endpoint: endpoint, Authorize: authorize, Audit: audit, AfterWrite: afterWrite})
		if err != nil {
			c.JSON(409, gin.H{"error": err.Error()})
			return
		}
		captureGateways.items[s.ID] = gateway
		go func() {
			<-endpoint.Done
			captureGateways.Lock()
			delete(captureGateways.items, s.ID)
			captureGateways.Unlock()
		}()
	}
	ticket, err := gateway.Ticket()
	if err != nil {
		c.JSON(409, gin.H{"error": "打开次数过多或会话已停止，请稍后重试"})
		return
	}
	if err = r.Store.Audit(c.Request.Context(), s.ID, user.ID, "native.open"); err != nil {
		captureError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"port": gateway.Port, "ticket": ticket})
}
