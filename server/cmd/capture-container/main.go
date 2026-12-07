// Builds only the reviewed capture context. Never installs a daemon or starts a worker.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testcenter-server/internal/capture"
	"time"
)

func main() {
	rootFlag := flag.String("root", "..", "actual TestCenter root")
	flag.Parse()
	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tag := "testcenter-capture:12.3.1-20261203"
	run := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, capture.CaptureDockerCLI, append([]string{"--host", capture.CaptureDockerHost}, args...)...)
		cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "DOCKER_CONFIG=" + capture.CaptureDockerConfigDir(), "DOCKER_BUILDKIT=0"}
		return cmd
	}
	before, err := capture.ContainerSourcesDigest(root)
	if err != nil {
		fail(err)
	}
	command := run("build", "--pull=false", "-t", tag, filepath.Join(root, "tools", "capture"))
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err = command.Run(); err != nil {
		fail(fmt.Errorf("fixed capture image build failed"))
	}
	image, err := run("image", "inspect", "--format", "{{.Id}}", tag).Output()
	if err != nil {
		fail(err)
	}
	imageID := strings.TrimSpace(string(image))
	check := run("run", "--rm", "--network", "none", "--read-only", "--user", "10001:10001", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--entrypoint", "python", imageID, "-c", "from mitmproxy import version;assert version.VERSION=='12.3.1';import os;assert os.getuid()==10001;assert not os.path.exists('/Users')")
	if check.Run() != nil {
		fail(fmt.Errorf("isolation/version check failed"))
	}
	after, err := capture.ContainerSourcesDigest(root)
	if err != nil || before != after {
		fail(fmt.Errorf("capture sources changed during build"))
	}
	config := capture.ContainerConfig{Image: imageID, DockerHost: capture.CaptureDockerHost, SourceSHA256: after}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		fail(err)
	}
	runtimeDir := filepath.Join(root, ".runtime")
	if err = os.MkdirAll(runtimeDir, 0700); err != nil {
		fail(err)
	}
	file, err := os.CreateTemp(runtimeDir, ".capture-container-*")
	if err != nil {
		fail(err)
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err != nil {
		file.Close()
		fail(err)
	}
	if _, err = file.Write(append(raw, '\n')); err != nil {
		file.Close()
		fail(err)
	}
	if err = file.Close(); err != nil {
		fail(err)
	}
	if err = os.Rename(file.Name(), filepath.Join(runtimeDir, "capture-container.json")); err != nil {
		fail(err)
	}
	fmt.Println("Fixed capture container configured; no platform restart, no proxy started.")
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
