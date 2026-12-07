package services

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testcenter-server/internal/capture"
	"testing"
)

func TestNativeOriginCannotUseUnrelatedPlatformAPIs(t *testing.T) {
	done := make(chan struct{})
	defer close(done)
	gateway, err := capture.NewNativeGateway(capture.GatewayConfig{SessionID: "b4360b9d-d37d-4cdf-86dd-a0944b5b6349", PublicHost: "127.0.0.1", FrontendOrigin: "http://127.0.0.1:5173", Endpoint: capture.NativeEndpoint{Port: 18081, Token: "fixture", Done: done}, Authorize: func(*http.Request) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	router := gin.New()
	router.Use(CaptureNativeOriginBoundary())
	router.GET("/api/unrelated", func(c *gin.Context) { c.Status(200) })
	for _, tc := range []struct {
		header, value string
		status        int
	}{{"Origin", gateway.Origin, 403}, {"Referer", gateway.Origin + "/", 403}, {"Origin", "http://127.0.0.1:5173", 200}, {"Origin", "", 200}} {
		req := httptest.NewRequest("GET", "/api/unrelated", nil)
		req.Header.Set(tc.header, tc.value)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != tc.status {
			t.Fatal("native isolation changed unrelated origins", tc, response.Code)
		}
	}
}
