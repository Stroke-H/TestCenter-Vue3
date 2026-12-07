package capture

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStopSessionWithPausedRequest(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("paused request unexpectedly reached upstream") }))
	defer upstream.Close()
	doc := EmptyRules()
	paused := debugRule("breakpoint", "request", "~http", "")
	paused.Timeout = 120
	paused.TimeoutAction = "abort"
	doc.Rules = []Rule{paused}
	engine := fixtureRuntime(t, store, root, s, doc)
	client := fixtureClient(t, store, s)
	completed := make(chan error, 1)
	go func() {
		response, err := client.Post(upstream.URL+"/paused", "text/plain", strings.NewReader("fixture"))
		if response != nil {
			response.Body.Close()
		}
		completed <- err
	}()
	waitBreakpoint(t, engine, s.ID)
	if err := engine.Stop(s.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for engine.IsActive(s.ID) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if engine.IsActive(s.ID) {
		t.Fatal("stop left paused worker alive")
	}
	select {
	case err := <-completed:
		if err == nil {
			t.Fatal("paused client unexpectedly succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("client did not finish after stop")
	}
	current, err := store.Session(context.Background(), s.ID, s.OwnerID)
	if err != nil || current.State != "stopped" {
		t.Fatal("stop state mismatch", err)
	}
}
