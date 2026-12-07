package services

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"
	"net"
	"net/url"
	"strings"
	"testcenter-server/internal/capture"
	"time"
)

func captureCertificateURL(id string) (string, error) {
	return captureCertificateURLForOrigin(PlatformBackendOrigin(), id)
}

func captureCertificateURLForOrigin(origin, id string) (string, error) {
	link, err := url.Parse(joinPlatformURL(origin, "/api/network-capture/sessions/"+url.PathEscape(id)+"/certificate.cer"))
	if err != nil || link.Hostname() == "" || link.User != nil || (link.Scheme != "http" && link.Scheme != "https") {
		return "", fmt.Errorf("平台后端固定入口配置不合法")
	}
	link.RawQuery = ""
	link.Fragment = ""
	return link.String(), nil
}

func captureDeviceCertificateHandler(resolve func(context.Context, string, string) (capture.Certificate, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		peer, _, err := net.SplitHostPort(c.Request.RemoteAddr)
		if err != nil || c.Request.URL.RawQuery != "" {
			c.AbortWithStatus(404)
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		cert, err := resolve(ctx, c.Param("session"), peer)
		if err != nil {
			c.JSON(404, gin.H{"error": "证书下载不可用：请确认会话正在采集，关闭手机Wi-Fi代理，并使用创建会话时指定IP的手机直接访问"})
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Content-Disposition", `attachment; filename="TestCenter-capture-ca.cer"`)
		c.Data(200, "application/x-x509-ca-cert", cert.DER)
	}
}

func captureActiveDeviceCertificate(ctx context.Context, id, peer string) (capture.Certificate, error) {
	captureModule.Lock()
	r := captureModule.runtime
	captureModule.Unlock()
	if r == nil {
		return capture.Certificate{}, capture.ErrNotFound
	}
	return r.DeviceCertificate(ctx, id, peer)
}

func captureMobileURL(id string) (string, error) {
	return captureMobileURLForOrigin(PlatformFrontendOrigin(), id)
}

func captureMobileURLForOrigin(origin, id string) (string, error) {
	front, err := url.Parse(joinPlatformURL(origin, "/network_capture"))
	if err != nil || front.Hostname() == "" || front.User != nil || (front.Scheme != "http" && front.Scheme != "https") {
		return "", fmt.Errorf("平台固定入口配置不合法")
	}
	front.RawQuery = ""
	front.Fragment = ""
	query := url.Values{}
	query.Set("capture_session", id)
	front.RawQuery = query.Encode()
	return front.String(), nil
}

func captureMobileGuide(c *gin.Context, _ *User, r *capture.Runtime, s capture.Session) {
	if s.State != "running" || !r.IsActive(s.ID) || s.ListenHost == "127.0.0.1" {
		c.JSON(409, gin.H{"error": "请先启动允许手机局域网IP的抓包会话"})
		return
	}
	selectedHost := RecommendedCaptureLANHost(c.Query("host"), c.Request.Host)
	frontOrigin := replaceOriginHost(PlatformFrontendOrigin(), selectedHost)
	backOrigin := replaceOriginHost(PlatformBackendOrigin(), selectedHost)
	link, err := captureMobileURLForOrigin(frontOrigin, s.ID)
	if err != nil {
		c.JSON(409, gin.H{"error": "平台固定入口配置不合法"})
		return
	}
	host, err := url.Parse(backOrigin)
	if err != nil || host.Hostname() == "" {
		c.JSON(409, gin.H{"error": "平台后端固定入口未配置"})
		return
	}
	png, err := qrcode.Encode(link, qrcode.Medium, 256)
	if err != nil {
		c.JSON(500, gin.H{"error": "二维码生成失败"})
		return
	}
	cert, err := r.PublicCertificate(c.Request.Context(), s)
	if err != nil {
		c.JSON(409, gin.H{"error": "公开CA证书尚未就绪或已过期，请确认会话启动成功后重试；本次不会生成或替换现有证书"})
		return
	}
	certificateURL, err := captureCertificateURLForOrigin(backOrigin, s.ID)
	if err != nil {
		c.JSON(409, gin.H{"error": "平台后端固定入口配置不合法"})
		return
	}
	certificatePNG, err := qrcode.Encode(certificateURL, qrcode.Medium, 256)
	if err != nil {
		c.JSON(500, gin.H{"error": "证书二维码生成失败"})
		return
	}
	if err = r.Store.Audit(c.Request.Context(), s.ID, s.OwnerID, "mobile.guide"); err != nil {
		captureError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{
		"url":          link,
		"qr":           "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		"proxy_host":   host.Hostname(),
		"proxy_port":   s.ProxyPort,
		"device_ip":    s.ListenHost,
		"instructions": fmt.Sprintf("使用IP为%s的手机，将Wi-Fi代理设为 %s:%d，然后用系统浏览器/Safari扫码下载公开CA证书，无需登录；会话停止后下载入口关闭。不会自动安装证书或配置系统代理。", s.ListenHost, host.Hostname(), s.ProxyPort),
		"certificate": gin.H{
			"url":        certificateURL,
			"qr":         "data:image/png;base64," + base64.StdEncoding.EncodeToString(certificatePNG),
			"subject":    cert.Subject,
			"sha256":     strings.ToUpper(cert.SHA256),
			"not_before": cert.NotBefore,
			"not_after":  cert.NotAfter,
		},
	})
}
