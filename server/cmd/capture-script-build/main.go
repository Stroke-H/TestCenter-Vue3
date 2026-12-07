package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testcenter-server/internal/capture"
	"time"
)

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func build() error {
	root, err := filepath.Abs("..")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	before, err := capture.ScriptSourcesDigest(root)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Join(root, ".runtime"), 0700); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(filepath.Join(root, ".runtime"), "capture-js-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if err = os.Mkdir(filepath.Join(temp, "licenses"), 0700); err != nil {
		return err
	}
	for _, name := range []string{"goja", "qrcode", "regexp2", "sourcemap", "pprof", "text", "go-runtime"} {
		data, e := os.ReadFile(filepath.Join(root, "tools", "capture-js", "licenses", name+".txt"))
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(temp, "licenses", name+".txt"), data, 0600); e != nil {
			return e
		}
	}
	notice, e := os.ReadFile(filepath.Join(root, "tools", "capture-js", "NOTICE.md"))
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(temp, "licenses", "NOTICE.md"), notice, 0600); e != nil {
		return e
	}
	command := exec.CommandContext(ctx, "/opt/homebrew/bin/go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(temp, "runner"), ".")
	command.Dir = filepath.Join(root, "tools", "capture-js")
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "HOME=" + os.Getenv("HOME"), "GOOS=linux", "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=0", "GOTOOLCHAIN=local"}
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if command.Run() != nil {
		return fmt.Errorf("JS helper编译失败")
	}
	dockerfile, err := os.ReadFile(filepath.Join(root, "tools", "capture-js", "Dockerfile"))
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(temp, "Dockerfile"), dockerfile, 0600); err != nil {
		return err
	}
	run := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, capture.CaptureDockerCLI, append([]string{"--host", capture.CaptureDockerHost}, args...)...)
		cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "DOCKER_CONFIG=" + capture.CaptureDockerConfigDir(), "DOCKER_BUILDKIT=0"}
		return cmd
	}
	cmd := run("build", "--pull=false", "-t", "testcenter-capture-js:1", temp)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if cmd.Run() != nil {
		return fmt.Errorf("JS隔离镜像构建失败")
	}
	image, err := run("image", "inspect", "--format", "{{.Id}}", "testcenter-capture-js:1").Output()
	if err != nil {
		return err
	}
	after, err := capture.ScriptSourcesDigest(root)
	if err != nil || after != before {
		return fmt.Errorf("构建时源码变化")
	}
	config := capture.ScriptConfig{Image: strings.TrimSpace(string(image)), SHA256: after}
	probe := run("run", "--rm", "--interactive", "--network", "none", "--read-only", "--user", "10001:10001", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--memory", "96m", "--pids-limit", "32", config.Image)
	probe.Stdin = bytes.NewBufferString(`{"phase":"request","script":"function onRequest(c,r){return r}","request":{"url":"https://example.test","method":"GET","headers":{},"body":""}}`)
	result, err := probe.Output()
	if err != nil || !bytes.Contains(result, []byte(`"message"`)) {
		return fmt.Errorf("JS镜像自检失败")
	}
	raw, _ := json.MarshalIndent(config, "", "  ")
	target := filepath.Join(root, ".runtime", "capture-script.json")
	file, err := os.CreateTemp(filepath.Dir(target), ".capture-script-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	file.Chmod(0600)
	if _, err = file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), target); err != nil {
		return err
	}
	fmt.Println("Fixed network-none JS sandbox ready; no platform restart.")
	return nil
}
