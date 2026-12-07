package capture

import (
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNativeGatewayAuthOriginCookieBoundaryAndRevokedWebSocket(t *testing.T) {
	var revoked atomic.Bool
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.Header.Get("Cookie"), "testcenter_session") || r.Header.Get("Authorization") != "Bearer native-fixture" {
			t.Error("platform cookie leaked or native authentication missing")
		}
		if r.URL.Path == "/updates" {
			conn, err := (&websocket.Upgrader{CheckOrigin: func(req *http.Request) bool { return req.Header.Get("Origin") == "http://"+r.Host }}).Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				kind, data, e := conn.ReadMessage()
				if e != nil {
					return
				}
				if conn.WriteMessage(kind, data) != nil {
					return
				}
			}
		}
		http.SetCookie(w, &http.Cookie{Name: "mitmproxy-auth-18081", Value: "must-not-reach-browser"})
		http.SetCookie(w, &http.Cookie{Name: "_mitmproxy_xsrf", Value: "xsrf-fixture"})
		w.Header().Set("Access-Control-Allow-Origin", "*")
		io.WriteString(w, "native-page")
	}))
	defer upstream.Close()
	parsed, _ := url.Parse(upstream.URL)
	port, _ := strconv.Atoi(parsed.Port())
	done := make(chan struct{})
	defer close(done)
	gateway, err := NewNativeGateway(GatewayConfig{SessionID: "b4360b9d-d37d-4cdf-86dd-a0944b5b6349", PublicHost: "127.0.0.1", FrontendOrigin: "http://127.0.0.1:5173", Endpoint: NativeEndpoint{Port: port, Token: "native-fixture", Done: done}, Authorize: func(r *http.Request) bool {
		cookie, e := r.Cookie("testcenter_session")
		return !revoked.Load() && e == nil && cookie.Value == "owner-fixture"
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base, _ := url.Parse(gateway.Origin)
	send := func(method, path, origin, body string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, gateway.Origin+path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		response, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		return response
	}
	if send("GET", "/", "", "").StatusCode != 401 {
		t.Fatal("anonymous raw gateway accepted")
	}
	ticket, _ := gateway.Ticket()
	jar.SetCookies(base, []*http.Cookie{{Name: "testcenter_session", Value: "other-user"}})
	if send("POST", "/bootstrap", "http://127.0.0.1:5173", "ticket="+ticket).StatusCode != 403 {
		t.Fatal("foreign owner accepted")
	}
	jar.SetCookies(base, []*http.Cookie{{Name: "testcenter_session", Value: "owner-fixture"}})
	if send("POST", "/bootstrap", "http://attacker.example.test", "ticket="+ticket).StatusCode != 403 {
		t.Fatal("untrusted bootstrap origin accepted")
	}
	if send("POST", "/bootstrap", "http://127.0.0.1:5173", "ticket="+ticket).StatusCode != 303 {
		t.Fatal("bootstrap failed")
	}
	if send("POST", "/bootstrap", "http://127.0.0.1:5173", "ticket="+ticket).StatusCode != 403 {
		t.Fatal("one-use ticket was replayable")
	}
	response := send("GET", "/", "", "")
	if response.StatusCode != 200 || response.Header.Get("Access-Control-Allow-Origin") != "" || !strings.Contains(response.Header.Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal("native response isolation missing")
	}
	for _, cookie := range response.Cookies() {
		if strings.HasPrefix(cookie.Name, "mitmproxy-auth") {
			t.Fatal("native auth cookie leaked")
		}
	}
	before := calls.Load()
	for _, input := range []struct{ method, path, origin string }{{"DELETE", "/flows/fixture", ""}, {"GET", "/", "http://127.0.0.1:5173"}, {"GET", "/%2e%2e/etc/passwd", ""}, {"GET", "/?token=forbidden", ""}} {
		if send(input.method, input.path, input.origin, "").StatusCode < 400 {
			t.Fatal("unsafe request accepted", input)
		}
	}
	if calls.Load() != before {
		t.Fatal("rejected traffic reached native server")
	}
	headers := http.Header{}
	headers.Set("Origin", gateway.Origin)
	cookieReq, _ := http.NewRequest("GET", gateway.Origin, nil)
	for _, cookie := range jar.Cookies(base) {
		cookieReq.AddCookie(cookie)
	}
	headers.Set("Cookie", cookieReq.Header.Get("Cookie"))
	wsURL := strings.Replace(gateway.Origin, "http:", "ws:", 1) + "/updates"
	connection, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatal("gateway websocket failed", err)
	}
	defer connection.Close()
	if err = connection.WriteMessage(websocket.TextMessage, []byte("synthetic-echo")); err != nil {
		t.Fatal(err)
	}
	connection.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := connection.ReadMessage()
	if err != nil || string(data) != "synthetic-echo" {
		t.Fatal("native WS state was not forwarded", err)
	}
	revoked.Store(true)
	connection.SetReadDeadline(time.Now().Add(4 * time.Second))
	if _, _, err = connection.ReadMessage(); err == nil {
		t.Fatal("revoked session websocket remained usable")
	}
	if send("GET", "/", "", "").StatusCode != 401 {
		t.Fatal("revoked viewer remained usable")
	}
}
