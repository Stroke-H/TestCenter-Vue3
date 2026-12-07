package capture

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var captureColimaDir = filepath.Join(captureHomeDir(), ".colima", "testcenter-capture")
var CaptureDockerHost = "unix://" + filepath.Join(captureColimaDir, "docker.sock")

func captureHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "/nonexistent"
	}
	return home
}

func CaptureDockerConfigDir() string { return filepath.Join(captureColimaDir, "cli") }
const CaptureDockerCLI = "/opt/homebrew/bin/docker"

// ContainerConfig is an explicit local deployment artifact, not a browser input.
// No host mounts, privileged flags, daemon socket or business credentials may
// reach the worker. Image is a locally verified immutable image ID.
type ContainerConfig struct {
	Image        string `json:"image"`
	DockerHost   string `json:"docker_host"`
	SourceSHA256 string `json:"source_sha256"`
	sourceRoot   string
}

func ContainerSourcesDigest(root string) (string, error) {
	hash := sha256.New()
	for _, name := range []string{"Dockerfile", ".dockerignore", "bridge.py", "debugging.py", "expert.py", "native_view.py"} {
		raw, err := os.ReadFile(filepath.Join(root, "tools", "capture", name))
		if err != nil {
			return "", err
		}
		hash.Write([]byte(name + "\x00"))
		hash.Write(raw)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

var imageIDPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func LoadContainerConfig(root string) (*ContainerConfig, error) {
	filename := filepath.Join(root, ".runtime", "capture-container.json")
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return nil, fmt.Errorf("抓包容器配置不安全")
	}
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var config ContainerConfig
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF || !imageIDPattern.MatchString(config.Image) || config.DockerHost != CaptureDockerHost {
		return nil, fmt.Errorf("抓包容器配置未通过固定目标校验")
	}
	digest, err := ContainerSourcesDigest(root)
	if err != nil || digest != config.SourceSHA256 {
		return nil, fmt.Errorf("抓包容器源码已变化，请重新构建隔离镜像")
	}
	config.sourceRoot = root
	return &config, nil
}
func (c ContainerConfig) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, CaptureDockerCLI, append([]string{"--host", c.DockerHost}, args...)...)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "DOCKER_CONFIG=" + CaptureDockerConfigDir()}
	return cmd
}
func (c ContainerConfig) ready(ctx context.Context) error {
	if c.sourceRoot != "" {
		digest, err := ContainerSourcesDigest(c.sourceRoot)
		if err != nil || digest != c.SourceSHA256 {
			return fmt.Errorf("抓包镜像源码摘要不一致，请重新构建")
		}
	}
	if c.DockerHost != CaptureDockerHost || !imageIDPattern.MatchString(c.Image) {
		return fmt.Errorf("隔离配置无效")
	}
	raw, err := c.command(ctx, "image", "inspect", "--format", "{{.Id}}", c.Image).Output()
	if err != nil || strings.TrimSpace(string(raw)) != c.Image {
		return fmt.Errorf("抓包专用容器引擎或固定镜像未就绪")
	}
	return nil
}
func captureContainerName(id string) string { return "tc-capture-" + id }
func captureVolumeName(id string) string    { return "tc-capture-data-" + id }

// stageFiles only transfers regular controlled input into an already-created
// worker. Tar names and uid/gid are generated here, never copied from an upload.
func (c ContainerConfig) stageFiles(ctx context.Context, id string, files map[string][]byte) error {
	if !validSessionID(id) {
		return ErrNotFound
	}
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	for name, data := range files {
		if !validContainerInput(name) || len(data) > 1024*1024 {
			return fmt.Errorf("隔离输入文件无效")
		}
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Uid: 10001, Gid: 10001}); err != nil {
			return err
		}
		if _, err := writer.Write(data); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	cmd := c.command(ctx, "cp", "-", captureContainerName(id)+":/capture/")
	cmd.Stdin = &buffer
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("隔离输入传输失败")
	}
	return nil
}
func validContainerInput(name string) bool {
	return name == "rules.json" || name == "conf/mitmproxy-ca.pem" || name == "conf/mitmproxy-ca-cert.pem" || regexp.MustCompile(`^resources/[a-f0-9]{32}\.mock$`).MatchString(name)
}
func containerArtifactLimit(name string) int64 {
	switch name {
	case "native.mitm", "native-edited.mitm":
		return 512 * 1024 * 1024
	case "health.json":
		return 4096
	case "conf/mitmproxy-ca.pem", "conf/mitmproxy-ca-cert.pem":
		return 1024 * 1024
	}
	if regexp.MustCompile(`^[a-f0-9]{32}\.body$`).MatchString(name) {
		return 1024 * 1024
	}
	return 0
}

// Read one regular tar entry without extracting paths or following links.
// A worker can run native scripts: all returned files remain untrusted input.
func readContainerTar(source io.Reader, name string, limit int64, target io.Writer) error {
	reader := tar.NewReader(source)
	header, err := reader.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Name != path.Base(name) || header.Size < 0 || header.Size > limit {
		return fmt.Errorf("隔离产物不是允许的普通文件或超过限制")
	}
	if _, err = io.CopyN(target, reader, header.Size); err != nil {
		return err
	}
	if _, err = reader.Next(); err != io.EOF {
		return fmt.Errorf("隔离产物包含额外条目")
	}
	return nil
}
func (c ContainerConfig) fetch(ctx context.Context, id, name, target string) error {
	limit := containerArtifactLimit(name)
	if !validSessionID(id) || limit == 0 {
		return ErrNotFound
	}
	cmd := c.command(ctx, "cp", captureContainerName(id)+":/capture/"+name, "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(target), ".capture-transfer-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		file.Close()
		return err
	}
	readErr := readContainerTar(stdout, name, limit, file)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	closeErr := file.Close()
	if readErr != nil || waitErr != nil || closeErr != nil {
		return fmt.Errorf("隔离产物传输失败或未通过普通文件校验")
	}
	return os.Rename(file.Name(), target)
}
func (c ContainerConfig) stop(id string) {
	if !validSessionID(id) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = c.command(ctx, "stop", "--time", "8", captureContainerName(id)).Run()
}
func (c ContainerConfig) remove(id string) {
	if !validSessionID(id) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Exact names plus caller-owned session id, never a system prune or wildcard.
	c.detachNetwork(id)
	_ = c.command(ctx, "rm", "--volumes", captureContainerName(id)).Run()
	_ = c.command(ctx, "volume", "rm", captureVolumeName(id)).Run()
	_ = c.command(ctx, "network", "rm", captureContainerName(id)).Run()
}
