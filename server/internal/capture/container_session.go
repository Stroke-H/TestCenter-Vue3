package capture

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type tcpRelay struct {
	closed      bool
	listener    net.Listener
	mu          sync.Mutex
	connections map[net.Conn]bool
}

var regexpBodyID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func newTCPRelay(host string, port, target int, allowed string) (*tcpRelay, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	relay := &tcpRelay{listener: listener, connections: map[net.Conn]bool{}}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			ipstr, _, _ := net.SplitHostPort(client.RemoteAddr().String())
			ip := net.ParseIP(ipstr)
			var ip4 net.IP
			if ip != nil {
				ip4 = ip.To4()
			}
			relay.mu.Lock()
			full := relay.closed || len(relay.connections) >= 1024
			relay.mu.Unlock()
			allowedMatch := ip != nil && (ip.IsLoopback() || ip.String() == allowed || (ip4 != nil && ip4.String() == allowed))
			if full || !allowedMatch {
				client.Close()
				continue
			}
			upstream, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(target)), 3*time.Second)
			if e != nil {
				client.Close()
				continue
			}
			relay.mu.Lock()
			if relay.closed {
				relay.mu.Unlock()
				client.Close()
				upstream.Close()
				return
			}
			relay.connections[client] = true
			relay.connections[upstream] = true
			relay.mu.Unlock()
			go func() {
				defer func() {
					client.Close()
					upstream.Close()
					relay.mu.Lock()
					delete(relay.connections, client)
					delete(relay.connections, upstream)
					relay.mu.Unlock()
				}()
				done := make(chan struct{}, 2)
				pipe := func(dst, src net.Conn) {
					_, _ = io.Copy(dst, src)
					if tcp, ok := dst.(*net.TCPConn); ok {
						_ = tcp.CloseWrite()
					}
					done <- struct{}{}
				}
				go pipe(upstream, client)
				go pipe(client, upstream)
				<-done
				select {
				case <-done:
				case <-time.After(2 * time.Second):
				}
			}()
		}
	}()
	return relay, nil
}
func (r *tcpRelay) Close() {
	if r == nil {
		return
	}
	r.listener.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	for conn := range r.connections {
		conn.Close()
	}
}
func randomCaptureToken() (string, error) {
	value := make([]byte, 32)
	_, err := rand.Read(value)
	return base64.RawURLEncoding.EncodeToString(value), err
}

// Called with the runtime lock after common ownership/quota/rule validation.
func (r *Runtime) startContainer(ctx context.Context, s Session, doc RuleDocument, plan LaunchPlan, caDir string) (returnErr error) {
	config := *r.Container
	if err := config.ready(ctx); err != nil {
		return err
	}
	proxyPort, err := freePort()
	if err != nil {
		return err
	}
	webPort, err := freePort()
	if err != nil {
		return err
	}
	bridge, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer func() {
		if returnErr != nil {
			bridge.Close()
		}
	}()
	token, err := randomCaptureToken()
	if err != nil {
		return err
	}
	nativeToken, err := randomCaptureToken()
	if err != nil {
		return err
	}
	worker := &Worker{done: make(chan struct{}), halt: make(chan struct{}), dir: plan.SessionDir, session: s, container: &config, nativePort: webPort, nativeToken: nativeToken}
	worker.session.ProxyPort, _ = strconv.Atoi(argumentValue(plan.Args, "--listen-port"))
	worker.control.pending = map[string]*commandSlot{}
	created := false
	defer func() {
		if returnErr != nil {
			if worker.server != nil {
				worker.server.Close()
			}
			worker.relay.Close()
			if created {
				config.remove(s.ID)
			}
		}
	}()
	if err = config.command(ctx, "network", "create", "--label", "testcenter.capture.session="+s.ID, captureContainerName(s.ID)).Run(); err != nil {
		return fmt.Errorf("无法创建专用会话网络")
	}
	created = true
	allowedPorts := append([]int{bridge.Addr().(*net.TCPAddr).Port}, r.containerTestHostPorts...)
	if err = config.isolateNetwork(ctx, s.ID, allowedPorts); err != nil {
		return err
	}
	raw, err := config.command(ctx, "network", "inspect", "--format", "{{(index .IPAM.Config 0).Gateway}}", captureContainerName(s.ID)).Output()
	gateway := strings.TrimSpace(string(raw))
	if err != nil || net.ParseIP(gateway) == nil {
		return fmt.Errorf("无法确认隔离网络")
	}
	args := []string{"create", "--name", captureContainerName(s.ID), "--label", "testcenter.capture.session=" + s.ID,
		"--network", captureContainerName(s.ID), "--read-only", "--user", "10001:10001", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "128", "--memory", "768m", "--memory-swap", "768m", "--cpus", "1", "--tmpfs", "/tmp:rw,nosuid,nodev,size=32m",
		"--log-driver", "local", "--log-opt", "max-size=1m", "--log-opt", "max-file=1", "--log-opt", "compress=false",
		"--mount", "type=volume,source=" + captureVolumeName(s.ID) + ",target=/capture",
		"--publish", "127.0.0.1:" + strconv.Itoa(proxyPort) + ":18080", "--publish", "127.0.0.1:" + strconv.Itoa(webPort) + ":18081"}
	environment := map[string]string{"CAP_SESSION": s.ID, "CAP_ROOT": "/capture", "CAP_CLIENT_IP": gateway, "CAP_BRIDGE": "http://host.lima.internal:" + strconv.Itoa(bridge.Addr().(*net.TCPAddr).Port) + "/event", "CAP_TOKEN": token, "CAP_WEB_TOKEN": nativeToken, "CAP_START_SEQUENCE": strconv.FormatUint(s.LastSequence, 10)}
	for name := range environment {
		args = append(args, "--env", name)
	}
	containerArchive := "/capture/native.mitm"
	if s.LastSequence > 0 {
		containerArchive = "+" + containerArchive
	}
	args = append(args, config.Image, "--mode", "regular", "--listen-host", "0.0.0.0", "--listen-port", "18080", "--set", "web_host=0.0.0.0", "--set", "web_port=18081", "--set", "web_open_browser=false", "--set", "confdir=/capture/conf", "--set", "block_global=true", "--set", "ssl_insecure=false", "--set", "stream_large_bodies=1m", "-s", "/opt/testcenter/bridge.py", "-w", containerArchive)
	for _, rule := range doc.Rules {
		if rule.Enabled {
			args = append(args, "--set", "connection_strategy=lazy")
			break
		}
	}
	command := config.command(ctx, args...)
	for name, value := range environment {
		command.Env = append(command.Env, name+"="+value)
	}
	if err = command.Run(); err != nil {
		return fmt.Errorf("无法创建受控非root抓包容器")
	}
	files := map[string][]byte{}
	files["rules.json"], _ = json.Marshal(doc)
	for _, name := range []string{"mitmproxy-ca.pem", "mitmproxy-ca-cert.pem"} {
		if value, e := os.ReadFile(filepath.Join(plan.ConfDir, name)); e == nil {
			files["conf/"+name] = value
		}
	}
	for _, rule := range doc.Rules {
		if rule.Asset != nil {
			value, e := r.readAsset(s.ID, rule.Asset)
			if e != nil {
				return e
			}
			files["resources/"+rule.Asset.ID+".mock"] = value
		}
	}
	if err = config.stageFiles(ctx, s.ID, files); err != nil {
		return err
	}
	host := "127.0.0.1"
	if s.ListenHost != "127.0.0.1" {
		host = "0.0.0.0"
	}
	worker.relay, err = newTCPRelay(host, worker.session.ProxyPort, proxyPort, s.ListenHost)
	if err != nil {
		return err
	}
	worker.server = &http.Server{Handler: r.containerEvents(worker, s, token, caDir), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	go worker.server.Serve(bridge)
	logFile, err := os.OpenFile(filepath.Join(plan.SessionDir, "worker.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	// The attaching CLI must outlive the HTTP start request's timeout.
	worker.cmd = config.command(context.Background(), "start", "--attach", captureContainerName(s.ID))
	worker.cmd.Dir = plan.SessionDir
	worker.cmd.Stdout = &boundedWorkerLog{file: logFile, remaining: 128 * 1024}
	worker.cmd.Stderr = worker.cmd.Stdout
	if err = r.Store.SetState(ctx, s, "starting", "", worker.session.ProxyPort); err != nil {
		logFile.Close()
		return err
	}
	if err = worker.cmd.Start(); err != nil {
		logFile.Close()
		return err
	}
	if err = config.applyNetwork(ctx, s.ID, doc.Network, bridge.Addr().(*net.TCPAddr).Port); err != nil {
		if worker.cmd.Process != nil {
			_ = worker.cmd.Process.Kill()
		}
		_ = worker.cmd.Wait()
		logFile.Close()
		return err
	}
	r.workers[s.ID] = worker
	go r.waitContainer(worker, logFile)
	go func() {
		select {
		case <-worker.done:
		case <-time.After(time.Hour):
			r.Stop(s.ID)
		}
	}()
	return nil
}
func argumentValue(args []string, name string) string {
	for i := 1; i < len(args); i++ {
		if args[i-1] == name {
			return args[i]
		}
	}
	return ""
}
func (r *Runtime) containerEvents(worker *Worker, s Session, token, caDir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/script", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "POST" || subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.CheckAuthority() != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		select {
		case <-worker.halt:
			http.Error(w, "stopped", 409)
			return
		default:
		}
		req.Body = http.MaxBytesReader(w, req.Body, 196608)
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "input limit", 413)
			return
		}
		result, err := r.RunScript(req.Context(), raw)
		if err != nil {
			http.Error(w, "sandbox failed or busy", 422)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(result)
	})
	mux.HandleFunc("/event", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "POST" || subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.CheckAuthority() != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, MaxEventBytes)
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "too large", 413)
			return
		}
		event, err := DecodeEvent(raw)
		if err != nil || event.SessionID != s.ID {
			http.Error(w, "invalid event", 400)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 8*time.Second)
		defer cancel()
		var payload struct {
			State string `json:"state"`
		}
		_ = json.Unmarshal(event.Payload, &payload)
		if event.Kind == "worker.state" && payload.State == "ready" {
			for _, name := range []string{"mitmproxy-ca.pem", "mitmproxy-ca-cert.pem"} {
				target := filepath.Join(worker.dir, "conf", name)
				if err = worker.container.fetch(ctx, s.ID, "conf/"+name, target); err != nil {
					http.Error(w, "ca unavailable", 500)
					return
				}
				if err = copyPrivate(target, filepath.Join(caDir, name)); err != nil {
					http.Error(w, "ca persistence failed", 500)
					return
				}
			}
		}
		if err = r.Store.Ingest(ctx, event, raw); err != nil {
			http.Error(w, "event unavailable", 409)
			return
		}
		if event.Kind == "worker.state" && payload.State == "ready" {
			if err = r.Store.MarkReady(ctx, s); err != nil {
				http.Error(w, "state unavailable", 503)
				return
			}
		}
		if event.Kind == "worker.command" {
			var result ControlResult
			if json.Unmarshal(event.Payload, &result) == nil {
				worker.control.resolve(result)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ack": event.Sequence, "commands": worker.control.commands()})
	})
	return mux
}
func (r *Runtime) waitContainer(worker *Worker, logFile *os.File) {
	err := worker.cmd.Wait()
	worker.haltOnce.Do(func() { close(worker.halt) })
	logFile.Close()
	worker.relay.Close()
	inspectCtx, inspectCancel := context.WithTimeout(context.Background(), 3*time.Second)
	running, _ := worker.container.command(inspectCtx, "inspect", "--format", "{{.State.Running}}", captureContainerName(worker.session.ID)).Output()
	inspectCancel()
	if strings.TrimSpace(string(running)) == "true" {
		worker.container.stop(worker.session.ID)
	}
	worker.server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	archiveErr := worker.container.fetch(ctx, worker.session.ID, "native.mitm", filepath.Join(worker.dir, "native.mitm"))
	_ = worker.container.fetch(ctx, worker.session.ID, "native-edited.mitm", filepath.Join(worker.dir, "native-edited.mitm"))
	healthErr := worker.container.fetch(ctx, worker.session.ID, "health.json", filepath.Join(worker.dir, "health.json"))
	worker.container.detachNetwork(worker.session.ID)
	// Keep only the stopped container/volume for lazy bodies, not active networks.
	r.mu.Lock()
	defer r.mu.Unlock()
	state, warning := "stopped", ""
	if err != nil && !worker.stop {
		state = "failed"
		warning = "隔离代理异常退出"
	}
	raw, readErr := os.ReadFile(filepath.Join(worker.dir, "health.json"))
	var health struct {
		Complete bool   `json:"complete"`
		Warning  string `json:"warning"`
	}
	if archiveErr != nil || healthErr != nil || readErr != nil || json.Unmarshal(raw, &health) != nil || !health.Complete || health.Warning != "" {
		warning = "隔离采集结束或产物完整性未确认，请检查原始归档"
	}
	r.persistCompletion(worker.session, state, warning, worker.session.ProxyPort)
	delete(r.workers, worker.session.ID)
	close(worker.done)
}
func (r *Runtime) EnsureBody(ctx context.Context, id, artifact string) error {
	r.fetchMu.Lock()
	defer r.fetchMu.Unlock()
	if !validSessionID(id) || !regexpBodyID.MatchString(artifact) {
		return ErrNotFound
	}
	target := filepath.Join(r.SessionDir(id), artifact+".body")
	if info, err := os.Lstat(target); err == nil && info.Mode().IsRegular() {
		return nil
	}
	if r.Container == nil {
		return ErrNotFound
	}
	if err := r.checkDisk(containerArtifactLimit(artifact + ".body")); err != nil {
		return err
	}
	return r.Container.fetch(ctx, id, artifact+".body", target)
}
func (r *Runtime) ContainerReady(ctx context.Context) bool {
	return r.Container != nil && r.Container.ready(ctx) == nil
}
func (r *Runtime) EnsureArchive(ctx context.Context, id, name string) error {
	r.fetchMu.Lock()
	defer r.fetchMu.Unlock()
	if !validSessionID(id) || (name != "native.mitm" && name != "native-edited.mitm") {
		return ErrNotFound
	}
	target := filepath.Join(r.SessionDir(id), name)
	if info, err := os.Lstat(target); err == nil && info.Mode().IsRegular() {
		return nil
	}
	if r.Container == nil || r.IsActive(id) {
		return ErrConflict
	}
	running, err := r.Container.command(ctx, "inspect", "--format", "{{.State.Running}}", captureContainerName(id)).Output()
	if err != nil || strings.TrimSpace(string(running)) != "false" {
		return fmt.Errorf("历史隔离容器尚未停止或不存在")
	}
	if err := r.checkDisk(containerArtifactLimit(name)); err != nil {
		return err
	}
	return r.Container.fetch(ctx, id, name, target)
}
