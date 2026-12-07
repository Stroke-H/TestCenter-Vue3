package services

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

func TestCaptureReclaimGateRejectsConcurrentRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(captureLifecycleMiddleware)
	router.DELETE("/sessions/:session", func(c *gin.Context) { c.Status(200) })
	router.GET("/sessions/:session", func(c *gin.Context) { c.Status(200) })
	id := "11111111-1111-4111-8111-111111111111"
	path := "/sessions/" + id
	gate, release := captureGateLease(id)
	defer release()
	gate.RLock()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("DELETE", path, nil))
	gate.RUnlock()
	if response.Code != 409 {
		t.Fatal("deletion raced a download", response.Code)
	}
	gate.Lock()
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
	other := httptest.NewRecorder()
	router.ServeHTTP(other, httptest.NewRequest("GET", "/sessions/22222222-2222-4222-8222-222222222222", nil))
	gate.Unlock()
	if other.Code != 200 {
		t.Fatal("another user's session blocked", other.Code)
	}
	if response.Code != 409 {
		t.Fatal("read raced deletion", response.Code)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("DELETE", path, nil))
	if response.Code != 200 {
		t.Fatal(response.Code)
	}
}
