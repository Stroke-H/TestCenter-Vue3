package capture

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Worker struct {
	halt        chan struct{}
	haltOnce    sync.Once
	container   *ContainerConfig
	nativePort  int
	nativeToken string
	relay       *tcpRelay
	control     workerControl
	cmd         *exec.Cmd
	server      *http.Server
	done        chan struct{}
	dir         string
	stop        bool
	session     Session
}
type boundedWorkerLog struct {
	mu        sync.Mutex
	file      *os.File
	remaining int
}

func (w *boundedWorkerLog) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	original := len(data)
	if len(data) > w.remaining {
		data = data[:w.remaining]
	}
	if len(data) > 0 {
		n, err := w.file.Write(data)
		w.remaining -= n
		if err != nil {
			return n, err
		}
	}
	return original, nil
}

type Runtime struct {
	containerTestHostPorts []int
	Container              *ContainerConfig
	authorityMu            sync.Mutex
	authorityChecked       time.Time
	Authority              func(context.Context) error
	revoked                atomic.Bool
	exportMu               sync.Mutex
	fetchMu                sync.Mutex
	mu                     sync.Mutex
	Root                   string
	DataRoot               string
	TrustedUpstreamCA      string
	Store                  Repository
	workers                map[string]*Worker
}

func NewRuntime(root string, store Repository) *Runtime {
	return &Runtime{Root: root, Store: store, workers: map[string]*Worker{}}
}
func (r *Runtime) PrivateRoot() string {
	if r.DataRoot != "" {
		return r.DataRoot
	}
	return filepath.Join(r.Root, "server", "data", "network-capture")
}
func (r *Runtime) SessionDir(id string) string { return filepath.Join(r.PrivateRoot(), "sessions", id) }
func (r *Runtime) Version(ctx context.Context) (string, error) {
	command := exec.CommandContext(ctx, filepath.Join(r.Root, ".runtime", "capture", "bin", "mitmdump"), "--version")
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1"}
	raw, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("隔离的 mitmproxy 运行时未就绪")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "Mitmproxy:") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "Mitmproxy:"))
			return v, ValidateEngineVersion(v)
		}
	}
	return "", fmt.Errorf("无法确认引擎版本")
}
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe capture directory")
	}
	return os.Chmod(path, 0700)
}
func copyPrivate(source, target string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 1024*1024 {
		return fmt.Errorf("unsafe certificate file")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0600)
}
func freePortOn(host string) (int, error) {
	if host == "" {
		host = "127.0.0.1"
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func freePort() (int, error) {
	return freePortOn("127.0.0.1")
}

func tryListenPort(host string, port int) bool {
	if port < 1024 || port > 65535 {
		return false
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// allocateProxyPort reuses a previous session port or picks a deterministic LAN
// proxy port for mobile devices (avoiding re-entering Wi-Fi proxy ports across runs)
// while falling back cleanly to an ephemeral port if occupied.
func allocateProxyPort(host string, s Session) (int, error) {
	if s.ProxyPort >= 1024 && tryListenPort(host, s.ProxyPort) {
		return s.ProxyPort, nil
	}
	if s.ListenHost != "" && s.ListenHost != "127.0.0.1" {
		sum := sha256.Sum256([]byte(s.OwnerID + "|" + s.ListenHost))
		base := 18080 + int(sum[0])<<2%900
		for offset := range 8 {
			candidate := base + offset
			if tryListenPort(host, candidate) {
				return candidate, nil
			}
		}
	}
	return freePortOn(host)
}
func (r *Runtime) IsActive(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.workers[id] != nil
}
func (r *Runtime) Start(ctx context.Context, s Session) error {
	if err := r.CheckAuthority(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fresh, readErr := r.Store.Session(ctx, s.ID, s.OwnerID)
	if readErr != nil {
		return readErr
	}
	if fresh.State != "draft" {
		return ErrConflict
	}
	return r.startLocked(ctx, fresh)
}

func (r *Runtime) Restart(ctx context.Context, s Session) error {
	if err := r.CheckAuthority(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fresh, readErr := r.Store.Session(ctx, s.ID, s.OwnerID)
	if readErr != nil {
		return readErr
	}
	if fresh.State != "stopped" && fresh.State != "failed" && fresh.State != "interrupted" {
		return ErrConflict
	}
	if r.workers[fresh.ID] != nil {
		return ErrConflict
	}
	if len(r.workers) >= 2 {
		return ErrQuota
	}
	if err := r.checkDisk(0); err != nil {
		return err
	}
	for _, w := range r.workers {
		if w != nil && w.session.OwnerID == fresh.OwnerID {
			return fmt.Errorf("每人同时只能运行一个抓包会话")
		}
	}
	rules, err := r.Store.Rules(ctx, fresh.ID, fresh.OwnerID)
	if err != nil {
		return err
	}
	if err = r.ValidateNativeRules(ctx, rules); err != nil {
		return err
	}
	if err = r.validateExecutionFeatures(ctx, fresh, rules); err != nil {
		return err
	}
	if err = r.validateAssets(fresh.ID, rules); err != nil {
		return err
	}
	if _, err = r.Version(ctx); err != nil {
		return err
	}
	store, ok := r.Store.(sessionManageStore)
	if !ok {
		return ErrConflict
	}
	for _, name := range []string{"worker.log", "health.json"} {
		p := filepath.Join(r.SessionDir(fresh.ID), name)
		if err = os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if r.Container != nil && fresh.Kind == Interactive {
		config := *r.Container
		if err = config.ready(ctx); err != nil {
			return err
		}
		config.detachNetwork(fresh.ID)
		_ = config.command(ctx, "container", "rm", captureContainerName(fresh.ID)).Run()
		_ = config.command(ctx, "network", "rm", captureContainerName(fresh.ID)).Run()
	}
	resetSession, err := store.PrepareRestart(ctx, fresh)
	if err != nil {
		return err
	}
	return r.startLocked(ctx, resetSession)
}

func (r *Runtime) startLocked(ctx context.Context, s Session) error {
	rules, err := r.Store.Rules(ctx, s.ID, s.OwnerID)
	if err != nil {
		return err
	}
	if err = r.ValidateNativeRules(ctx, rules); err != nil {
		return err
	}
	if err = r.validateExecutionFeatures(ctx, s, rules); err != nil {
		return err
	}
	if err = r.validateAssets(s.ID, rules); err != nil {
		return err
	}
	if len(r.workers) >= 2 {
		return ErrQuota
	}
	if err := r.checkDisk(0); err != nil {
		return err
	}
	for _, w := range r.workers {
		if w != nil && w.session.OwnerID == s.OwnerID {
			return fmt.Errorf("每人同时只能运行一个抓包会话")
		}
	}
	version, err := r.Version(ctx)
	if err != nil {
		return err
	}
	// The baseline remains loopback unless a single explicit private device IP
	// is configured. Native UI is always loopback-only and not published yet.
	host := "127.0.0.1"
	if s.ListenHost != "127.0.0.1" {
		ip := net.ParseIP(s.ListenHost)
		if ip == nil || !ip.IsPrivate() {
			return fmt.Errorf("设备 IP 必须是局域网地址")
		}
		host = "0.0.0.0"
	}
	proxyPort, err := allocateProxyPort(host, s)
	if err != nil {
		return err
	}
	webPort := 0
	if s.Kind == Interactive {
		webPort, err = freePort()
		if err != nil {
			return err
		}
	}
	plan, err := BuildLaunchPlan(LaunchConfig{SessionID: s.ID, RuntimeRoot: filepath.Join(r.Root, ".runtime", "capture"), PrivateRoot: r.PrivateRoot(), Kind: s.Kind, ProxyPort: proxyPort, WebPort: webPort, DetectedVersion: version})
	if err != nil {
		return err
	}
	if host != "127.0.0.1" {
		for i := range plan.Args {
			if i > 0 && plan.Args[i-1] == "--listen-host" {
				plan.Args[i] = host
			}
		}
	}
	if err = privateDir(plan.ConfDir); err != nil {
		return err
	}
	rulesJSON, _ := json.Marshal(rules)
	if err = os.WriteFile(filepath.Join(plan.SessionDir, "rules.json"), rulesJSON, 0600); err != nil {
		return err
	}
	caDir := filepath.Join(r.PrivateRoot(), "ca", fmt.Sprintf("%x", shaOwner(s.OwnerID)))
	if err = privateDir(caDir); err != nil {
		return err
	}
	for _, name := range []string{"mitmproxy-ca.pem", "mitmproxy-ca-cert.pem"} {
		err = copyPrivate(filepath.Join(caDir, name), filepath.Join(plan.ConfDir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if r.Container != nil && s.Kind == Interactive {
		return r.startContainer(ctx, s, rules, plan, caDir)
	}
	bridge, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	secret := make([]byte, 32)
	if _, err = rand.Read(secret); err != nil {
		bridge.Close()
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(secret)
	worker := &Worker{done: make(chan struct{}), dir: plan.SessionDir, session: s}
	worker.control.pending = map[string]*commandSlot{}
	worker.session.ProxyPort = proxyPort
	mux := http.NewServeMux()
	mux.HandleFunc("/event", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "POST" || subtle.ConstantTimeCompare([]byte(req.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.CheckAuthority() != nil {
			http.Error(w, "control lease unavailable", 503)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, MaxEventBytes)
		raw, e := io.ReadAll(req.Body)
		if e != nil {
			http.Error(w, "too large", 413)
			return
		}
		event, e := DecodeEvent(raw)
		if e != nil || event.SessionID != s.ID {
			http.Error(w, "invalid event", 400)
			return
		}
		timeout, cancel := context.WithTimeout(req.Context(), 8*time.Second)
		defer cancel()
		if event.Kind == "worker.state" {
			var p struct {
				State string `json:"state"`
			}
			json.Unmarshal(event.Payload, &p)
			if p.State == "ready" {
				for _, name := range []string{"mitmproxy-ca.pem", "mitmproxy-ca-cert.pem"} {
					if e = copyPrivate(filepath.Join(plan.ConfDir, name), filepath.Join(caDir, name)); e != nil {
						http.Error(w, "ca persistence failed", 500)
						return
					}
				}
			}
		}
		if e = r.Store.Ingest(timeout, event, raw); e != nil {
			http.Error(w, "event unavailable", 409)
			return
		}
		if event.Kind == "worker.state" {
			var payload struct {
				State string `json:"state"`
			}
			if json.Unmarshal(event.Payload, &payload) == nil && payload.State == "ready" {
				if e = r.Store.MarkReady(timeout, s); e != nil {
					http.Error(w, "state unavailable", 503)
					return
				}
			}
		}
		if event.Kind == "worker.command" {
			var result ControlResult
			if json.Unmarshal(event.Payload, &result) == nil {
				worker.control.resolve(result)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ack": event.Sequence, "commands": worker.control.commands()})
	})
	worker.server = &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	go worker.server.Serve(bridge)
	addon := filepath.Join(r.Root, "tools", "capture", "bridge.py")
	nativePath := filepath.Join(plan.SessionDir, "native.mitm")
	if s.LastSequence > 0 {
		nativePath = "+" + nativePath
	}
	plan.Args = append(plan.Args, "-s", addon, "-w", nativePath,
		"--set", "stream_large_bodies=1m")
	for _, rule := range rules.Rules {
		if rule.Enabled {
			plan.Args = append(plan.Args, "--set", "connection_strategy=lazy")
			break
		}
	}
	if r.TrustedUpstreamCA != "" {
		info, e := os.Lstat(r.TrustedUpstreamCA)
		if e != nil || !filepath.IsAbs(r.TrustedUpstreamCA) || !info.Mode().IsRegular() {
			worker.server.Close()
			return fmt.Errorf("invalid trusted upstream CA")
		}
		plan.Args = append(plan.Args, "--set", "ssl_verify_upstream_trusted_ca="+r.TrustedUpstreamCA)
	}
	worker.cmd = exec.Command(plan.Executable, plan.Args...)
	worker.cmd.Dir = plan.SessionDir
	worker.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1",
		"CAP_SESSION=" + s.ID, "CAP_ROOT=" + plan.SessionDir, "CAP_CLIENT_IP=" + s.ListenHost,
		"CAP_BRIDGE=http://" + bridge.Addr().String() + "/event", "CAP_TOKEN=" + token,
		"CAP_START_SEQUENCE=" + strconv.FormatUint(s.LastSequence, 10)}
	// Native output may contain tokens/URLs: private, bounded and never returned
	// by the download API or mixed into the platform terminal.
	logFile, err := os.OpenFile(filepath.Join(plan.SessionDir, "worker.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		worker.server.Close()
		return err
	}
	workerLog := &boundedWorkerLog{file: logFile, remaining: 128 * 1024}
	worker.cmd.Stdout = workerLog
	worker.cmd.Stderr = workerLog
	if err = r.Store.SetState(ctx, s, "starting", "", proxyPort); err != nil {
		logFile.Close()
		worker.server.Close()
		return err
	}
	if err = worker.cmd.Start(); err != nil {
		logFile.Close()
		worker.server.Close()
		r.Store.SetState(ctx, s, "failed", "代理启动失败", 0)
		return fmt.Errorf("代理启动失败")
	}
	r.workers[s.ID] = worker
	go func() {
		err := worker.cmd.Wait()
		logFile.Close()
		// done() drains a bounded bridge queue before the process exits.
		worker.server.Close()
		r.mu.Lock()
		defer r.mu.Unlock()
		state := "stopped"
		warning := ""
		if err != nil && !worker.stop {
			state = "failed"
			warning = "代理异常退出，请创建新会话"
		}
		complete := false
		if raw, e := os.ReadFile(filepath.Join(worker.dir, "health.json")); e == nil {
			var health struct {
				Warning  string `json:"warning"`
				Complete bool   `json:"complete"`
			}
			complete = json.Unmarshal(raw, &health) == nil && health.Complete
			if json.Unmarshal(raw, &health) == nil && health.Warning != "" {
				warning = "部分采集数据未完整送达或已达到资源上限；原始归档可能不完整"
			}
		}
		if !complete && warning == "" {
			warning = "采集结束完整性未确认；部分事件或归档可能未完整保存"
		}
		if r.revoked.Load() {
			warning = "控制租约丢失，代理已停止；采集可能不完整"
		}
		r.persistCompletion(s, state, warning, proxyPort)
		delete(r.workers, s.ID)
		close(worker.done)
	}()
	// Each capture ends within one hour. This is separate from existing tasks.
	go func() {
		select {
		case <-worker.done:
			return
		case <-time.After(time.Hour):
			r.Stop(s.ID)
		}
	}()
	return nil
}
func shaOwner(owner string) [32]byte { return sha256.Sum256([]byte(owner)) }
func (r *Runtime) Stop(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	worker := r.workers[id]
	if worker == nil {
		return ErrConflict
	}
	worker.stop = true
	if worker.halt != nil {
		worker.haltOnce.Do(func() { close(worker.halt) })
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r.Store.SetState(ctx, worker.session, "stopping", "", worker.session.ProxyPort)
	if worker.container != nil {
		go worker.container.stop(id)
		return nil
	}
	if err := worker.cmd.Process.Signal(os.Interrupt); err != nil {
		return err
	}
	go func() {
		select {
		case <-worker.done:
			return
		case <-time.After(15 * time.Second):
			worker.cmd.Process.Kill()
		}
	}()
	return nil
}
