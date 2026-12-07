package services

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

func TestCaptureRequiresAuthenticationBeforeAnyStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterNetworkCaptureRoutes(router.Group("/api"))
	for _, route := range []struct{ method, path string }{
		{"GET", "/status"}, {"GET", "/sessions"}, {"POST", "/sessions"},
		{"POST", "/sessions/fixture/start"}, {"POST", "/sessions/fixture/stop"},
		{"GET", "/sessions/fixture/flows"}, {"GET", "/sessions/fixture/flows/f1"},
		{"GET", "/sessions/fixture/flows/f1/body"}, {"GET", "/sessions/fixture/download"},
		{"GET", "/sessions/fixture/rules"}, {"PUT", "/sessions/fixture/rules"}, {"POST", "/sessions/fixture/clone"},
		{"GET", "/sessions/fixture/breakpoints"}, {"POST", "/sessions/fixture/control"},
		{"GET", "/sessions/fixture/rules/versions"}, {"GET", "/sessions/fixture/rules/versions/1"},
		{"POST", "/sessions/fixture/assets"},
		{"POST", "/imports/har"}, {"POST", "/sessions/fixture/script/preview"}, {"GET", "/sessions/fixture/mobile-guide"},
		{"POST", "/sessions/fixture/native/open"},
		{"GET", "/sessions/fixture/expert?flow_id=fixture"},
	} {
		request := httptest.NewRequest(route.method, "/api/network-capture"+route.path, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != 401 {
			t.Fatalf("%s %s returned %d", route.method, route.path, recorder.Code)
		}
	}
}
func TestCaptureCompatibilityKeysAreOpenForAllLoggedInUsers(t *testing.T) {
	for _, name := range []string{"ordinary", "minghong", " MINGHONG "} {
		permissions := DefaultDashboardPermissions(name)
		expected := true
		for _, key := range []string{"dashboard.network_capture.visible", "capture.operate", "capture.export"} {
			if permissions[key] != expected {
				t.Fatalf("unexpected %s default for %s", key, name)
			}
		}
		if !permissions["dashboard.com_api_commit.visible"] {
			t.Fatal("capture changed unrelated API permission")
		}
	}
}

func TestCaptureRejectsUntrustedCredentialedOrigins(t *testing.T) {
	t.Setenv("TESTCENTER_FRONTEND_ORIGIN", "https://platform.example.test")
	for _, tc := range []struct {
		origin, host string
		want         bool
	}{
		{"https://platform.example.test", "backend.example.test", true},
		{"http://strokeh.local:5173", "strokeh.local:8080", true},
		{"http://192.168.1.5:5173", "192.168.1.5:8080", true},
		{"http://localhost:5173", "localhost:8080", true},
		{"https://attacker.example.test", "192.168.1.5:8080", false},
		{"http://192.168.1.6:5173", "192.168.1.5:8080", false},
		{"http://192.168.1.5:9000", "192.168.1.5:8080", false},
		{"https://platform.example.test.evil.test", "backend.example.test", false},
	} {
		if got := captureOriginAllowed(tc.origin, tc.host); got != tc.want {
			t.Fatalf("unexpected origin result for %s", tc.origin)
		}
	}
}
