package services

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testcenter-server/internal/capture"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCaptureMobileLinkHasOnlySessionLocator(t *testing.T) {
	t.Setenv("TESTCENTER_FRONTEND_ORIGIN", "http://strokeh.local:5173/?secret=synthetic#private")
	link, err := captureMobileURL("fixture-session")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Host != "strokeh.local:5173" || parsed.Path != "/network_capture" || len(parsed.Query()) != 1 || parsed.Query().Get("capture_session") != "fixture-session" || parsed.User != nil || parsed.Fragment != "" {
		t.Fatal("unexpected navigation payload")
	}
	t.Setenv("TESTCENTER_FRONTEND_ORIGIN", "http://synthetic:private@strokeh.local:5173")
	if _, err = captureMobileURL("fixture-session"); err == nil {
		t.Fatal("credential-bearing origin accepted")
	}
}

func TestCaptureCertificateLinkUsesConfiguredBackendWithoutCredentials(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	t.Setenv("TESTCENTER_BACKEND_ORIGIN", "http://strokeh.local:8080/?secret=synthetic#private")
	link, err := captureCertificateURL(id)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Host != "strokeh.local:8080" || parsed.Path != "/api/network-capture/sessions/"+id+"/certificate.cer" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		t.Fatal("unexpected public certificate locator")
	}
	for _, origin := range []string{"http://synthetic:private@strokeh.local:8080", "javascript:alert(1)", "://invalid"} {
		t.Setenv("TESTCENTER_BACKEND_ORIGIN", origin)
		if _, err = captureCertificateURL(id); err == nil {
			t.Fatal("unsafe origin accepted")
		}
	}
}

func TestCaptureCertificateHTTPOnlyPublicBytesAndActualPeer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const id = "11111111-1111-4111-8111-111111111111"
	path := "/api/network-capture/sessions/" + id + "/certificate.cer"
	var seenPeer string
	resolve := func(_ context.Context, session, peer string) (capture.Certificate, error) {
		seenPeer = peer
		if session != id || peer != "192.168.50.20" {
			return capture.Certificate{}, capture.ErrNotFound
		}
		return capture.Certificate{DER: []byte("synthetic public DER")}, nil
	}
	router := gin.New()
	router.GET("/api/network-capture/sessions/:session/certificate.cer", captureDeviceCertificateHandler(resolve))
	for _, tc := range []struct {
		name, method, path, remote string
		status                     int
	}{
		{"declared device needs no account", "GET", path, "192.168.50.20:1234", 200},
		{"other device spoofing forwarded header", "GET", path, "192.168.50.21:1234", 404},
		{"loopback proxy cannot bypass", "GET", path, "127.0.0.1:1234", 404},
		{"query refused", "GET", path + "?kind=private", "192.168.50.20:1234", 404},
		{"invalid remote", "GET", path, "invalid", 404},
		{"post refused", "POST", path, "192.168.50.20:1234", 404},
		{"private filename refused", "GET", strings.Replace(path, "certificate.cer", "mitmproxy-ca.pem", 1), "192.168.50.20:1234", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seenPeer = ""
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr = tc.remote
			req.Header.Set("X-Forwarded-For", "192.168.50.20")
			req.Header.Set("X-Real-IP", "192.168.50.20")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatal("unexpected status", res.Code)
			}
			if tc.status == 200 {
				if res.Body.String() != "synthetic public DER" || res.Header().Get("Content-Type") != "application/x-x509-ca-cert" || res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Header().Get("Content-Disposition"), ".cer") {
					t.Fatal("invalid certificate response")
				}
			} else if strings.Contains(res.Body.String(), "synthetic public DER") {
				t.Fatal("failed request leaked bytes")
			}
			if tc.name == "other device spoofing forwarded header" && seenPeer != "192.168.50.21" {
				t.Fatal("forwarded header trusted")
			}
		})
	}
}

func TestCapturePublicCertificateCannotInitializeRuntime(t *testing.T) {
	captureModule.Lock()
	previous := captureModule.runtime
	captureModule.runtime = nil
	captureModule.Unlock()
	t.Cleanup(func() { captureModule.Lock(); captureModule.runtime = previous; captureModule.Unlock() })
	if _, err := captureActiveDeviceCertificate(context.Background(), "11111111-1111-4111-8111-111111111111", "192.168.50.20"); err == nil {
		t.Fatal("uninitialized capture runtime accepted")
	}
	captureModule.Lock()
	defer captureModule.Unlock()
	if captureModule.runtime != nil {
		t.Fatal("public download initialized control runtime")
	}
}

func TestRecommendedCaptureLANHostSkipsDotLocalAndFakeIP(t *testing.T) {
	addrs := PlatformLANAddresses()
	for _, addr := range addrs {
		if strings.HasPrefix(addr.IP, "198.18.") || strings.HasPrefix(addr.IP, "198.19.") || strings.HasPrefix(addr.IP, "127.") {
			t.Fatalf("unexpected non-LAN address in PlatformLANAddresses: %+v", addr)
		}
	}
	t.Setenv("TESTCENTER_LAN_HOST", "MacMini.local")
	t.Setenv("TESTCENTER_BACKEND_ORIGIN", "")
	got := RecommendedCaptureLANHost("", "MacMini.local:8080")
	if len(addrs) > 0 && (got == "MacMini.local" || got != addrs[0].IP) {
		t.Fatalf("expected physical LAN IP %q instead of %q", addrs[0].IP, got)
	}
	if len(addrs) > 0 {
		last := addrs[len(addrs)-1].IP
		if picked := RecommendedCaptureLANHost(last, "127.0.0.1:8080"); picked != last {
			t.Fatalf("expected allowlisted host switch to %q, got %q", last, picked)
		}
		if spoofed := RecommendedCaptureLANHost("203.0.113.5", "127.0.0.1:8080"); spoofed != addrs[0].IP {
			t.Fatalf("expected non-local host override to be ignored, got %q", spoofed)
		}
	}
}
