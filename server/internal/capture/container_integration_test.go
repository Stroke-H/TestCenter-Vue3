package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestContainerNativeEditingSameMasterAndArchiveIsolation(t *testing.T) {
	if os.Getenv("TESTCENTER_CAPTURE_CONTAINER_INTEGRATION") != "1" {
		t.Skip("explicit dedicated-VM synthetic integration only")
	}
	store, root := integrationStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	config := ContainerConfig{DockerHost: CaptureDockerHost}
	image, err := config.command(ctx, "image", "inspect", "--format", "{{.Id}}", "testcenter-capture:12.3.1-20261203").Output()
	if err != nil {
		t.Fatal("dedicated image not built")
	}
	config.Image = strings.TrimSpace(string(image))
	s := syntheticSession(t, store, Interactive)
	t.Cleanup(func() { config.remove(s.ID) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "original-wire-data")
	}))
	defer upstream.Close()
	upstreamURL, _ := url.Parse(upstream.URL)
	upstreamPort, _ := strconv.Atoi(upstreamURL.Port())
	engine := fixtureRuntime(t, store, root, s, EmptyRules(), func(r *Runtime) {
		r.Container = &config
		r.containerTestHostPorts = []int{upstreamPort}
		t.Cleanup(func() {
			if t.Failed() {
				raw, _ := os.ReadFile(filepath.Join(r.SessionDir(s.ID), "worker.log"))
				if len(raw) > 8192 {
					raw = raw[len(raw)-8192:]
				}
				t.Log(regexp.MustCompile(`token=[^\s]+`).ReplaceAllString(string(raw), "token=[redacted]"))
			}
		})
	})
	target := strings.Replace(upstream.URL, "127.0.0.1", "host.lima.internal", 1)
	response, err := fixtureClient(t, store, s).Get(target + "/fixture")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || string(body) != "original-wire-data" {
		t.Fatalf("container altered/unavailable: %s %v", body, err)
	}
	var flowID string
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		page, e := store.Flows(context.Background(), s.ID, "http", "", 1)
		if e == nil && len(page.Items) > 0 {
			var flow FlowSummary
			json.Unmarshal(page.Items[0], &flow)
			if flow.ResponseStatus != nil {
				flowID = flow.ID
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if flowID == "" {
		t.Fatal("container events did not reach platform SQL")
	}
	var blockedCalls atomic.Int32
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { blockedCalls.Add(1); w.WriteHeader(200) }))
	defer blocked.Close()
	blockedResponse, blockedErr := fixtureClient(t, store, s).Get(strings.Replace(blocked.URL, "127.0.0.1", "host.lima.internal", 1) + "/must-be-blocked")
	if blockedErr == nil {
		io.Copy(io.Discard, blockedResponse.Body)
		blockedResponse.Body.Close()
		if blockedResponse.StatusCode == 200 {
			t.Fatal("unapproved host port was reachable")
		}
	}
	if blockedCalls.Load() != 0 {
		t.Fatal("native sandbox reached unapproved Mac service")
	}
	worker := engine.workers[s.ID]
	nativeBase := fmt.Sprintf("http://127.0.0.1:%d", worker.nativePort)
	req, _ := http.NewRequest("GET", nativeBase+"/options", nil)
	req.Header.Set("Authorization", "Bearer "+worker.nativeToken)
	nativeClient := &http.Client{Timeout: 5 * time.Second}
	response, err = nativeClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || strings.Contains(string(raw), worker.nativeToken) {
		t.Fatal("native auth failed or token leaked")
	}
	wsHeaders := http.Header{}
	wsHeaders.Set("Authorization", "Bearer "+worker.nativeToken)
	conn, wsResponse, err := websocket.DefaultDialer.Dial(strings.Replace(nativeBase, "http:", "ws:", 1)+"/updates", wsHeaders)
	if err != nil {
		t.Fatal("native websocket failed", err)
	}
	defer conn.Close()
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(req.URL, wsResponse.Cookies())
	nativeClient.Jar = jar
	var xsrf string
	for _, cookie := range wsResponse.Cookies() {
		if cookie.Name == "_mitmproxy_xsrf" {
			xsrf = cookie.Value
		}
	}
	if xsrf == "" {
		t.Fatal("native XSRF cookie missing")
	}
	mutation := func(method, path, payload string) []byte {
		t.Helper()
		req, _ := http.NewRequest(method, nativeBase+path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+worker.nativeToken)
		req.Header.Set("X-XSRFToken", xsrf)
		res, e := nativeClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(res.Body)
		res.Body.Close()
		if e != nil || res.StatusCode != 200 {
			t.Fatal("native mutation failed", method, path, res.StatusCode, e)
		}
		return raw
	}
	request, _ := http.NewRequest("PUT", nativeBase+"/flows/"+flowID, strings.NewReader(`{"response":{"content":"edited-native-data","code":201}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+worker.nativeToken)
	request.Header.Set("X-XSRFToken", xsrf)
	response, err = nativeClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("native edit rejected", response.StatusCode)
	}
	var ref BodyRef
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		detail, e := store.Detail(context.Background(), s.ID, flowID)
		if e == nil {
			var value struct {
				Status int     `json:"response_status"`
				Body   BodyRef `json:"response_body"`
			}
			json.Unmarshal(detail, &value)
			if value.Status == 201 {
				ref = value.Body
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ref.ArtifactID == "" {
		t.Fatal("native edit not synchronized")
	}
	mutation("PUT", "/options", `{"view_filter":"~u /hidden-only-no-match"}`)
	inspected, inspectErr := engine.Inspect(context.Background(), s, flowID)
	if inspectErr != nil || !strings.Contains(string(inspected), `"changed":true`) {
		t.Fatal("native option revision change not visible", inspectErr)
	}
	duplicate := strings.Trim(string(mutation("POST", "/flows/"+flowID+"/duplicate", `{}`)), "\" \n")
	if !validSessionID(duplicate) {
		t.Fatal("native duplicate returned invalid id")
	}
	waitCount := func(want int) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			page, e := store.Flows(context.Background(), s.ID, "http", "/fixture", 1)
			if e == nil && page.Total == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("native hidden add/remove not synchronized", want)
	}
	waitCount(2)
	mutation("PUT", "/flows/"+duplicate, `{"response":{"code":202}}`)
	if _, e := engine.Control(context.Background(), s.ID, "native.refresh", map[string]string{"flow_id": duplicate}); e != nil {
		t.Fatal(e)
	}
	duplicateData, e := store.Detail(context.Background(), s.ID, duplicate)
	var duplicateSummary struct {
		Status int `json:"response_status"`
	}
	if e != nil || json.Unmarshal(duplicateData, &duplicateSummary) != nil || duplicateSummary.Status != 202 {
		t.Fatal("hidden native edit not synchronized", e, duplicateSummary.Status)
	}
	mutation("DELETE", "/flows/"+duplicate, `{}`)
	waitCount(1)
	if _, e := store.Detail(context.Background(), s.ID, flowID); e != nil {
		t.Fatal("native filter accidentally removed original platform record")
	}
	mutation("PUT", "/options", `{"view_filter":null}`)
	hostConfigRaw, e := config.command(context.Background(), "inspect", "--format", "{{json .HostConfig}}", captureContainerName(s.ID)).Output()
	if e != nil {
		t.Fatal(e)
	}
	var hostConfig struct {
		Privileged     bool
		ReadonlyRootfs bool
		Memory         int64
		CapDrop        []string
		Binds          []string
		SecurityOpt    []string
		NetworkMode    string
	}
	if json.Unmarshal(hostConfigRaw, &hostConfig) != nil || hostConfig.Privileged || !hostConfig.ReadonlyRootfs || hostConfig.Memory > 768*1024*1024 || len(hostConfig.Binds) > 0 || len(hostConfig.CapDrop) != 1 || hostConfig.CapDrop[0] != "ALL" || hostConfig.NetworkMode != captureContainerName(s.ID) {
		t.Fatal("container isolation flags drifted")
	}
	script := []byte("from mitmproxy import ctx\nimport os\ndef response(flow):\n assert os.getuid()==10001\n assert not os.path.exists('/Users')\n assert not os.path.exists('/var/run/docker.sock')\n try:\n  open('/etc/testcenter-write-probe','w')\n except OSError:\n  pass\n else:\n  raise RuntimeError('root was writable')\n with open('/capture/script-isolation-ok','w') as output:\n  output.write('isolated')\n flow.response.headers['X-Isolation']='non-root-container'\n ctx.master.view.update([flow])\n")
	scriptName := "resources/" + strings.Repeat("b", 32) + ".mock"
	if e = config.stageFiles(context.Background(), s.ID, map[string][]byte{scriptName: script}); e != nil {
		t.Fatal(e)
	}
	scriptResult := mutation("POST", "/commands/script.run", `{"arguments":["@all","/capture/`+scriptName+`"]}`)
	if strings.Contains(string(scriptResult), `"error"`) {
		t.Fatal("native script.run command failed")
	}
	marker, e := config.command(context.Background(), "exec", captureContainerName(s.ID), "python", "-c", "print(open('/capture/script-isolation-ok').read())").Output()
	if e != nil || strings.TrimSpace(string(marker)) != "isolated" {
		t.Fatal("native script isolation test did not execute", e)
	}
	if err = engine.EnsureBody(context.Background(), s.ID, ref.ArtifactID); err != nil {
		t.Fatal("lazy body transfer failed", err)
	}
	saved, err := os.ReadFile(filepath.Join(engine.SessionDir(s.ID), ref.ArtifactID+".body"))
	if err != nil || string(saved) != "edited-native-data" {
		t.Fatal("edit/body mismatch", err)
	}
	verified, verifyErr := engine.ReadBodyPreview(context.Background(), s, ref)
	if verifyErr != nil || verified.Text != "edited-native-data" || verified.Integrity != "sha256-verified" {
		t.Fatal("container body integrity mismatch", verifyErr)
	}
	snapshot, err := engine.Inspect(context.Background(), s, flowID)
	if err != nil || !strings.Contains(string(snapshot), `"rules_match":true`) {
		t.Fatal("same-master inspection unavailable", err)
	}
	// Untrusted container files must never be extracted as host symlinks.
	if _, err = config.command(context.Background(), "exec", captureContainerName(s.ID), "ln", "-s", "/etc/passwd", "/capture/"+strings.Repeat("a", 32)+".body").Output(); err != nil {
		t.Fatal(err)
	}
	if err = engine.EnsureBody(context.Background(), s.ID, strings.Repeat("a", 32)); err == nil {
		t.Fatal("symlink body escaped validation")
	}
	if err = engine.Stop(s.ID); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(35 * time.Second)
	for engine.IsActive(s.ID) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if engine.IsActive(s.ID) {
		t.Fatal("container did not stop")
	}
	for name, want := range map[string]string{"native.mitm": "original-wire-data", "native-edited.mitm": "edited-native-data"} {
		raw, e := os.ReadFile(filepath.Join(engine.SessionDir(s.ID), name))
		if e != nil || !strings.Contains(string(raw), want) {
			t.Fatal("raw/edited archives not distinct", name, e)
		}
	}
}
