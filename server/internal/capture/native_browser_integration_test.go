package capture

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Opt-in fixture for the real bundled native web UI. Its cookie is synthetic;
// it never logs into the platform or captures any existing user traffic.
func TestNativeBrowserHelper(t *testing.T) {
	if os.Getenv("CAPTURE_NATIVE_BROWSER_HELPER") != "yes" {
		t.Skip("interactive synthetic browser fixture only")
	}
	store, root := integrationStore(t)
	config, err := LoadContainerConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	s := syntheticSession(t, store, Interactive)
	t.Cleanup(func() { config.remove(s.ID) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"fixture":"original-native-browser"}`)
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)
	upstreamPort, _ := strconv.Atoi(upstreamURL.Port())
	engine := fixtureRuntime(t, store, root, s, EmptyRules(), func(r *Runtime) { r.Container = config; r.containerTestHostPorts = []int{upstreamPort} })
	response, err := fixtureClient(t, store, s).Get(strings.Replace(upstream.URL, "127.0.0.1", "host.lima.internal", 1) + "/browser-fixture")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	var gateway *NativeGateway
	finished := make(chan struct{})
	var once sync.Once
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/finish" {
			once.Do(func() { close(finished) })
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/unrelated-api" {
			t.Error("native browser escaped its CSP to unrelated API")
			w.WriteHeader(403)
			return
		}
		if gateway == nil {
			w.WriteHeader(503)
			return
		}
		ticket, e := gateway.Ticket()
		if e != nil {
			w.WriteHeader(409)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Synthetic capture fixture</title><form method="POST" action="%s/bootstrap" target="_blank" rel="noopener"><input type="hidden" name="ticket" value="%s"><button>打开原生专家视图</button></form>`, gateway.Origin, ticket)
	}))
	defer fixture.Close()
	endpoint, err := engine.NativeEndpoint(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	gateway, err = NewNativeGateway(GatewayConfig{SessionID: s.ID, PublicHost: "127.0.0.1", FrontendOrigin: fixture.URL, Endpoint: endpoint, Authorize: func(r *http.Request) bool {
		cookie, e := r.Cookie("testcenter_session")
		return e == nil && cookie.Value == "capture-browser-fixture"
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	fmt.Println("NATIVE_CAPTURE_BROWSER_FIXTURE " + fixture.URL)
	select {
	case <-finished:
	case <-time.After(90 * time.Second):
		t.Fatal("browser fixture timed out")
	}
}
