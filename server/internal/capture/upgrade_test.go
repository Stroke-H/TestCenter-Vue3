package capture

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeSourceDriftFailsBeforeAnyWorkerCommand(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "tools", "capture")
	if err := os.MkdirAll(source, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Dockerfile", ".dockerignore", "bridge.py", "debugging.py", "expert.py", "native_view.py"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("synthetic fixed content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	digest, err := ContainerSourcesDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	config := ContainerConfig{Image: "sha256:" + strings.Repeat("a", 64), DockerHost: CaptureDockerHost, SourceSHA256: digest}
	runtime := filepath.Join(root, ".runtime")
	if err = os.MkdirAll(runtime, 0700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(config)
	path := filepath.Join(runtime, "capture-container.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadContainerConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(source, "bridge.py"), []byte("synthetic changed content"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadContainerConfig(root); err == nil {
		t.Fatal("source drift was accepted at load")
	}
	// Canceled command context plus expected drift message proves validation
	// occurs before invoking any engine/worker or changing the local config.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = loaded.ready(ctx); err == nil || !strings.Contains(err.Error(), "源码摘要不一致") {
		t.Fatal("drift reached engine command", err)
	}
	preserved, err := os.ReadFile(path)
	if err != nil || string(preserved) != string(raw) {
		t.Fatal("upgrade rewrote config", err)
	}
}
func TestUpgradeRejectsNewContractWithoutDroppingV1Extensions(t *testing.T) {
	for _, version := range []string{"", "12.3.0", "12.4.0", "13.0.0"} {
		if ValidateEngineVersion(version) == nil {
			t.Fatal("unverified engine accepted", version)
		}
	}
	original := []byte(`{"version":1,"session_id":"11111111-1111-4111-8111-111111111111","sequence":1,"kind":"flow.upsert","flow_id":"f","payload":{"id":"f","kind":"unknown","native_type":"future-native","extensions":{"future_data":"retain-in-detail"}}}`)
	event, err := DecodeEvent(original)
	if err != nil || !strings.Contains(string(event.Payload), "retain-in-detail") {
		t.Fatal(err)
	}
	event.Version = 2
	newer, _ := json.Marshal(event)
	if _, err = DecodeEvent(newer); err == nil {
		t.Fatal("new contract silently accepted")
	}
	summary, err := projectFlowSummary(event.Payload)
	if err != nil || strings.Contains(string(summary), "retain-in-detail") || !strings.Contains(string(event.Payload), "retain-in-detail") {
		t.Fatal("extension not preserved exclusively in detail", err)
	}
}
