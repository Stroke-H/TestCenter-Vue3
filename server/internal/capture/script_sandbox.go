package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ScriptConfig struct {
	Image  string `json:"image"`
	SHA256 string `json:"source_sha256"`
}

func ScriptSourcesDigest(root string) (string, error) {
	hash := sha256.New()
	for _, name := range []string{"main.go", "go.mod", "go.sum", "Dockerfile", "NOTICE.md", "licenses/goja.txt", "licenses/qrcode.txt", "licenses/regexp2.txt", "licenses/sourcemap.txt", "licenses/pprof.txt", "licenses/text.txt", "licenses/go-runtime.txt"} {
		data, err := os.ReadFile(filepath.Join(root, "tools", "capture-js", name))
		if err != nil {
			return "", err
		}
		hash.Write([]byte(name + "\x00"))
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func LoadScriptConfig(root string) (ScriptConfig, error) {
	var result ScriptConfig
	path := filepath.Join(root, ".runtime", "capture-script.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return result, fmt.Errorf("JS隔离环境未构建")
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &result) != nil || !imageIDPattern.MatchString(result.Image) {
		return result, fmt.Errorf("JS隔离配置不合法")
	}
	digest, err := ScriptSourcesDigest(root)
	if err != nil || digest != result.SHA256 {
		return result, fmt.Errorf("JS隔离源码已变化，请重建")
	}
	return result, nil
}

var scriptSlots = make(chan struct{}, 2)

func (r *Runtime) validateExecutionFeatures(ctx context.Context, s Session, doc RuleDocument) error {
	if doc.Network != nil && doc.Network.Enabled && (s.Kind != Interactive || r.Container == nil) {
		return fmt.Errorf("弱网仅支持专用VM的容器交互会话")
	}
	for _, rule := range doc.Rules {
		if rule.Kind == "script" && rule.Enabled {
			if s.Kind != Interactive || r.Container == nil || !r.ScriptReady(ctx) {
				return fmt.Errorf("JS规则仅支持已构建断网沙箱的容器交互会话")
			}
		}
	}
	return nil
}

type boundedScriptOutput struct{ bytes.Buffer }

func (w *boundedScriptOutput) Write(data []byte) (int, error) {
	if w.Len()+len(data) > 262144 {
		return 0, fmt.Errorf("script_output_limit")
	}
	return w.Buffer.Write(data)
}
func (r *Runtime) ScriptReady(ctx context.Context) bool {
	config, err := LoadScriptConfig(r.Root)
	if err != nil {
		return false
	}
	c := ContainerConfig{DockerHost: CaptureDockerHost, Image: config.Image}
	return c.ready(ctx) == nil
}
func (r *Runtime) RunScript(ctx context.Context, payload json.RawMessage) (json.RawMessage, error) {
	if len(payload) > 196608 || !json.Valid(payload) {
		return nil, fmt.Errorf("脚本输入超限或格式不正确")
	}
	select {
	case scriptSlots <- struct{}{}:
		defer func() { <-scriptSlots }()
	default:
		return nil, fmt.Errorf("JS沙箱繁忙，请稍后重试")
	}
	config, err := LoadScriptConfig(r.Root)
	if err != nil {
		return nil, err
	}
	c := ContainerConfig{DockerHost: CaptureDockerHost, Image: config.Image}
	job := "tc-capture-js-" + uuid.NewString()
	deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	defer func() {
		cleanup, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		_ = c.command(cleanup, "rm", "--force", job).Run()
	}()
	command := c.command(deadline, "run", "--rm", "--interactive", "--name", job, "--network", "none", "--read-only", "--user", "10001:10001", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "32", "--memory", "96m", "--memory-swap", "96m", "--cpus", "0.5", "--log-driver", "none", "--env", "GOMEMLIMIT=32MiB", "--env", "GOMAXPROCS=1", config.Image)
	output := &boundedScriptOutput{}
	command.Stdin = bytes.NewReader(payload)
	command.Stdout = output
	command.Stderr = io.Discard
	if command.Run() != nil {
		return nil, fmt.Errorf("JS隔离执行失败、超时或资源超限；未应用更改")
	}
	var result struct {
		Message json.RawMessage `json:"message"`
		Error   string          `json:"error"`
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF || result.Error != "" || len(result.Message) == 0 {
		return nil, fmt.Errorf("JS脚本失败或使用了不支持的能力；未应用更改")
	}
	return bytes.Clone(result.Message), nil
}
