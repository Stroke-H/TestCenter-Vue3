package services

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// IOSAppLogsStreamHandler relays SwiftyDebug SSE without buffering or persisting logs.
func IOSAppLogsStreamHandler(c *gin.Context) {
	if _, err := CurrentUserFromRequest(c); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录后连接日志服务"})
		return
	}
	raw := strings.TrimSpace(c.Query("url"))
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	source, err := url.Parse(raw)
	if err != nil || source.Hostname() == "" || source.User != nil || (source.Scheme != "http" && source.Scheme != "https") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效的 HTTP 或 HTTPS 日志地址"})
		return
	}
	if source.Path == "" || source.Path == "/" {
		source.Path = "/logs"
	}
	source.Fragment = ""
	// LAN devices are expected; block local/metadata destinations on the actual dial
	// rather than relying on a separate DNS lookup that could be rebound.
	transport := &http.Transport{
		ResponseHeaderTimeout: 10 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, candidate := range ips {
				ip := candidate.IP
				if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
					return nil, fmt.Errorf("日志地址不可指向本机或链路本地地址")
				}
			}
			var lastErr error
			for _, candidate := range ips {
				conn, err := (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("未找到日志设备")
			}
			return nil, lastErr
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, source.String(), nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "日志地址无效"})
		return
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := client.Do(request)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法连接日志服务，请检查设备地址、日志开关及局域网连接"})
		return
	}
	defer response.Body.Close()
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || contentType != "text/event-stream" {
		c.JSON(http.StatusBadGateway, gin.H{"error": "该地址未返回 SSE 日志流，请填写设备地址或完整日志接口地址"})
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	c.Writer.Flush()
	buffer := make([]byte, 32*1024)
	for {
		n, err := response.Body.Read(buffer)
		if n > 0 {
			if _, writeErr := c.Writer.Write(buffer[:n]); writeErr != nil {
				return
			}
			c.Writer.Flush()
		}
		if err != nil {
			return
		}
	}
}
