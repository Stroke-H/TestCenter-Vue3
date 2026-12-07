package capture

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type NativeEndpoint struct {
	Port  int
	Token string
	Done  <-chan struct{}
}

func (r *Runtime) NativeEndpoint(ctx context.Context, s Session) (NativeEndpoint, error) {
	if _, err := r.Store.Session(ctx, s.ID, s.OwnerID); err != nil {
		return NativeEndpoint{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	worker := r.workers[s.ID]
	if worker == nil || worker.container == nil || worker.nativePort == 0 || worker.stop {
		return NativeEndpoint{}, fmt.Errorf("仅当前容器交互式会话支持完整原生视图")
	}
	return NativeEndpoint{Port: worker.nativePort, Token: worker.nativeToken, Done: worker.halt}, nil
}

type GatewayConfig struct {
	SessionID, PublicHost, FrontendOrigin string
	Endpoint                              NativeEndpoint
	Authorize                             func(*http.Request) bool
	Audit                                 func(*http.Request) error
	AfterWrite                            func(context.Context, string) error
}
type NativeGateway struct {
	config     GatewayConfig
	Origin     string
	Port       int
	server     *http.Server
	proxy      *httputil.ReverseProxy
	mu         sync.Mutex
	tickets    map[string]time.Time
	viewerHash [32]byte
	expires    time.Time
	sockets    map[*websocket.Conn]bool
	closed     bool
}

var nativePorts struct {
	sync.Mutex
	used map[int]bool
}

// Never reuse a native Origin within one backend lifetime: cached native pages
// cannot acquire a newly created session at an old listening port.
func IsNativePort(port int) bool {
	nativePorts.Lock()
	defer nativePorts.Unlock()
	return nativePorts.used[port]
}
func listenNative() (net.Listener, error) {
	nativePorts.Lock()
	defer nativePorts.Unlock()
	if nativePorts.used == nil {
		nativePorts.used = map[int]bool{}
	}
	for port := 19080; port < 20080; port++ {
		if nativePorts.used[port] {
			continue
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
		if err == nil {
			nativePorts.used[port] = true
			return listener, nil
		}
	}
	return nil, fmt.Errorf("原生视图独立Origin端口已用尽，请正常加载后端后再试")
}
func NewNativeGateway(config GatewayConfig) (*NativeGateway, error) {
	if !validSessionID(config.SessionID) || config.Endpoint.Port < 1024 || config.Endpoint.Token == "" || config.Authorize == nil {
		return nil, ErrConflict
	}
	front, err := url.Parse(config.FrontendOrigin)
	if err != nil || front.Scheme != "http" || front.Hostname() != config.PublicHost || front.Path != "" || front.RawQuery != "" {
		return nil, fmt.Errorf("原生视图当前需要同主机的局域网HTTP平台入口")
	}
	listener, err := listenNative()
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	target, _ := url.Parse("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(config.Endpoint.Port)))
	gateway := &NativeGateway{config: config, Origin: "http://" + net.JoinHostPort(config.PublicHost, strconv.Itoa(port)), Port: port, tickets: map[string]time.Time{}, sockets: map[*websocket.Conn]bool{}}
	proxy := httputil.NewSingleHostReverseProxy(target)
	original := proxy.Director
	proxy.Director = func(req *http.Request) {
		original(req)
		req.Host = target.Host
		req.Header.Set("Authorization", "Bearer "+config.Endpoint.Token)
		req.Header.Del("X-Forwarded-Host")
		req.Header.Del("X-Forwarded-Proto")
		req.Header.Del("Referer")
		xsrf := ""
		for _, cookie := range req.Cookies() {
			if cookie.Name == "_mitmproxy_xsrf" {
				xsrf = cookie.String()
			}
		}
		req.Header.Del("Cookie")
		if xsrf != "" {
			req.Header.Set("Cookie", xsrf)
		}
		if req.Header.Get("Origin") != "" {
			req.Header.Set("Origin", target.String())
		}
	}
	proxy.Transport = &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext, ResponseHeaderTimeout: 10 * time.Second, IdleConnTimeout: 15 * time.Second}
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.Request.Method != "GET" && res.Request.Method != "HEAD" && config.AfterWrite != nil {
			parts := strings.Split(strings.Trim(res.Request.URL.Path, "/"), "/")
			if len(parts) >= 2 && parts[0] == "flows" && validSessionID(parts[1]) {
				ctx, cancel := context.WithTimeout(res.Request.Context(), 4*time.Second)
				syncErr := config.AfterWrite(ctx, parts[1])
				cancel()
				if syncErr != nil {
					res.Header.Set("X-TestCenter-Sync", "unconfirmed")
				}
			}
		}
		cookies := res.Cookies()
		res.Header.Del("Set-Cookie")
		for _, cookie := range cookies {
			if cookie.Name == "_mitmproxy_xsrf" {
				res.Header.Add("Set-Cookie", cookie.String())
			}
		}
		res.Header.Del("Access-Control-Allow-Origin")
		res.Header.Del("Access-Control-Allow-Credentials")
		if location := res.Header.Get("Location"); location != "" {
			parsed, e := url.Parse(location)
			if e != nil || (parsed.IsAbs() && parsed.Host != target.Host) {
				return fmt.Errorf("unexpected native redirect")
			}
			if parsed.IsAbs() {
				res.Header.Set("Location", gateway.Origin+parsed.RequestURI())
			}
		}
		secureNativeHeaders(res.Header, gateway.Origin)
		return nil
	}
	proxy.ErrorLog = log.New(io.Discard, "", 0)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "原生引擎连接不可用", 502)
	}
	gateway.proxy = proxy
	gateway.server = &http.Server{Handler: gateway, ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	go gateway.server.Serve(listener)
	go func() { <-config.Endpoint.Done; gateway.Close() }()
	return gateway, nil
}
func secureNativeHeaders(header http.Header, origin string) {
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "same-origin")
	header.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; connect-src 'self' "+strings.Replace(origin, "http:", "ws:", 1)+"; img-src 'self' data:; style-src 'self' 'unsafe-inline'; form-action 'self'; frame-src 'none'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
}
func (g *NativeGateway) Ticket() (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return "", ErrConflict
	}
	for token, deadline := range g.tickets {
		if time.Now().After(deadline) {
			delete(g.tickets, token)
		}
	}
	if len(g.tickets) >= 16 {
		return "", ErrQuota
	}
	token, err := randomCaptureToken()
	if err == nil {
		g.tickets[token] = time.Now().Add(30 * time.Second)
	}
	return token, err
}
func (g *NativeGateway) cookieName() string { return "tc-capture-" + g.config.SessionID }
func (g *NativeGateway) valid(req *http.Request) bool {
	cookie, err := req.Cookie(g.cookieName())
	if err != nil {
		return false
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	g.mu.Lock()
	valid := !g.closed && time.Now().Before(g.expires) && subtle.ConstantTimeCompare(hash[:], g.viewerHash[:]) == 1
	g.mu.Unlock()
	return valid && g.config.Authorize(req)
}
func (g *NativeGateway) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	secureNativeHeaders(w.Header(), g.Origin)
	if remote, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
		ip := net.ParseIP(remote)
		if ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
			http.Error(w, "仅支持本机和局域网访问", 403)
			return
		}
	}
	if req.Host != strings.TrimPrefix(g.Origin, "http://") {
		http.Error(w, "不受信任的访问主机", 403)
		return
	}
	select {
	case <-g.config.Endpoint.Done:
		http.Error(w, "会话已停止", 409)
		return
	default:
	}
	if req.URL.Path == "/bootstrap" {
		if req.Method != "POST" || req.Header.Get("Origin") != g.config.FrontendOrigin || !g.config.Authorize(req) {
			http.Error(w, "请从平台打开原生视图", 403)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 2048)
		if req.ParseForm() != nil {
			http.Error(w, "无效参数", 400)
			return
		}
		ticket := req.PostForm.Get("ticket")
		g.mu.Lock()
		deadline, ok := g.tickets[ticket]
		delete(g.tickets, ticket)
		g.mu.Unlock()
		if !ok || time.Now().After(deadline) {
			http.Error(w, "打开凭据过期，请回平台重新打开", 403)
			return
		}
		viewer, err := randomCaptureToken()
		if err != nil {
			http.Error(w, "暂时无法打开", 500)
			return
		}
		g.mu.Lock()
		g.viewerHash = sha256.Sum256([]byte(viewer))
		g.expires = time.Now().Add(time.Hour)
		g.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: g.cookieName(), Value: viewer, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 3600})
		http.Redirect(w, req, "/", 303)
		return
	}
	if origin := req.Header.Get("Origin"); origin != "" && origin != g.Origin {
		http.Error(w, "访问来源不匹配", 403)
		return
	}
	if ref := req.Header.Get("Referer"); ref != "" {
		parsed, e := url.Parse(ref)
		if e != nil || parsed.Scheme+"://"+parsed.Host != g.Origin {
			http.Error(w, "引用来源不匹配", 403)
			return
		}
	}
	if req.Method != "GET" && req.Method != "HEAD" && req.Header.Get("Origin") != g.Origin {
		http.Error(w, "操作来源不匹配", 403)
		return
	}
	if !g.valid(req) {
		http.Error(w, "请返回平台重新打开原生视图", 401)
		return
	}
	if req.URL.RawQuery != "" {
		query := req.URL.Query()
		if query.Has("token") {
			http.Error(w, "不接受URL认证参数", 400)
			return
		}
	}
	if strings.Contains(req.URL.Path, "..") || strings.Contains(req.URL.Path, "\\") || strings.Contains(req.URL.EscapedPath(), "%2f") || strings.Contains(req.URL.Path, "//") {
		http.Error(w, "不支持的路径", 400)
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, 8*1024*1024)
	if req.Method != "GET" && req.Method != "HEAD" && req.Method != "OPTIONS" && g.config.Audit != nil {
		if g.config.Audit(req) != nil {
			http.Error(w, "原生操作审计暂不可用", 503)
			return
		}
	}
	if websocket.IsWebSocketUpgrade(req) {
		if req.URL.Path != "/updates" {
			http.Error(w, "无效WebSocket入口", 400)
			return
		}
		g.websocket(w, req)
		return
	}
	g.proxy.ServeHTTP(w, req)
}
func (g *NativeGateway) websocket(w http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Origin") != g.Origin {
		http.Error(w, "WebSocket来源不匹配", 403)
		return
	}
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+g.config.Endpoint.Token)
	var cookies []string
	for _, cookie := range req.Cookies() {
		if cookie.Name == "_mitmproxy_xsrf" {
			cookies = append(cookies, cookie.String())
		}
	}
	headers.Set("Cookie", strings.Join(cookies, "; "))
	target := "ws://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(g.config.Endpoint.Port)) + "/updates"
	headers.Set("Origin", strings.Replace(target, "ws:", "http:", 1)[:strings.LastIndex(strings.Replace(target, "ws:", "http:", 1), "/updates")])
	upstream, response, err := (&websocket.Dialer{HandshakeTimeout: 5 * time.Second, Proxy: nil}).DialContext(req.Context(), target, headers)
	if err != nil {
		http.Error(w, "原生WebSocket不可用", 502)
		return
	}
	extra := http.Header{}
	if response != nil {
		for _, cookie := range response.Cookies() {
			if cookie.Name == "_mitmproxy_xsrf" {
				extra.Add("Set-Cookie", cookie.String())
			}
		}
	}
	client, err := (&websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == g.Origin }}).Upgrade(w, req, extra)
	if err != nil {
		upstream.Close()
		return
	}
	client.SetReadLimit(4 * 1024 * 1024)
	upstream.SetReadLimit(4 * 1024 * 1024)
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		client.Close()
		upstream.Close()
		return
	}
	g.sockets[client] = true
	g.sockets[upstream] = true
	g.mu.Unlock()
	defer func() {
		client.Close()
		upstream.Close()
		g.mu.Lock()
		delete(g.sockets, client)
		delete(g.sockets, upstream)
		g.mu.Unlock()
	}()
	done := make(chan struct{}, 2)
	copyMessages := func(source, target *websocket.Conn) {
		for {
			kind, data, e := source.ReadMessage()
			if e != nil {
				break
			}
			target.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if target.WriteMessage(kind, data) != nil {
				break
			}
		}
		done <- struct{}{}
	}
	go copyMessages(client, upstream)
	go copyMessages(upstream, client)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if !g.valid(req) {
				return
			}
		case <-g.config.Endpoint.Done:
			return
		}
	}
}
func (g *NativeGateway) Close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	for socket := range g.sockets {
		socket.Close()
	}
	g.mu.Unlock()
	g.server.Close()
	if transport, ok := g.proxy.Transport.(*http.Transport); ok {
		transport.CloseIdleConnections()
	}
}
func NativeTokenHash(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}
