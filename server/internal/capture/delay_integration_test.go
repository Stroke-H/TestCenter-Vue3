package capture

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPDelayUsesSameMasterWithoutBlockingOtherFlows(t *testing.T) {
	store, root := integrationStore(t)
	s := syntheticSession(t, store, Automated)
	requestDelay := debugRule("delay", "request", "~u /slow$", "")
	requestDelay.Timeout = 1
	responseDelay := debugRule("delay", "response", "~u /slow$", "")
	responseDelay.Timeout = 1
	doc := EmptyRules()
	doc.Rules = []Rule{requestDelay, responseDelay}
	engine := fixtureRuntime(t, store, root, s, doc)
	upstreamSeen := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			upstreamSeen <- struct{}{}
		}
		io.WriteString(w, "unchanged")
	}))
	defer upstream.Close()
	client := fixtureClient(t, store, s)
	done := make(chan error, 1)
	started := time.Now()
	go func() {
		response, err := client.Get(upstream.URL + "/slow")
		if err == nil {
			raw, e := io.ReadAll(response.Body)
			response.Body.Close()
			if e != nil {
				err = e
			} else if string(raw) != "unchanged" {
				err = io.ErrUnexpectedEOF
			}
		}
		done <- err
	}()
	select {
	case <-upstreamSeen:
	case <-time.After(10 * time.Second):
		t.Fatal("delayed request never reached upstream")
	}
	if time.Since(started) < 900*time.Millisecond {
		t.Fatal("request delay not applied")
	}
	// The slow response is waiting inside an async delay. Unmatched traffic and
	// the existing bridge must continue; no time.sleep or host network mutation.
	response, err := client.Get(upstream.URL + "/fast")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	select {
	case <-done:
		t.Fatal("response delay blocked another flow or did not delay")
	default:
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("delayed response did not finish")
	}
	if time.Since(started) < 1900*time.Millisecond {
		t.Fatal("response delay not applied")
	}
	deadline := time.Now().Add(5 * time.Second)
	recorded := false
	for time.Now().Before(deadline) {
		page, err := store.Flows(context.Background(), s.ID, "http", "/slow", 1)
		if err == nil && len(page.Items) == 1 {
			// Flow id comes from the SQL record, not a second proxy instance.
			var summary FlowSummary
			if json.Unmarshal(page.Items[0], &summary) == nil {
				detail, e := store.Detail(context.Background(), s.ID, summary.ID)
				if e == nil && strings.Count(string(detail), "delayed_1s") == 2 {
					recorded = true
					break
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !recorded {
		t.Fatal("request and response delay traces were not retained")
	}
	inspectionCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	snapshot, inspectErr := engine.Inspect(inspectionCtx, s, "")
	cancel()
	if inspectErr != nil || !strings.Contains(string(snapshot), `"rules_match":true`) {
		t.Fatal("nonempty rule document digest mismatch", inspectErr)
	}
	if !engine.IsActive(s.ID) {
		t.Fatal("HTTP delay stopped the master")
	}
}
