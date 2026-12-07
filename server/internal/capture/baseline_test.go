package capture

import (
	"path/filepath"
	"strings"
	"testing"
)

func baselineConfig() LaunchConfig {
	return LaunchConfig{
		SessionID:   "b4360b9d-d37d-4cdf-86dd-a0944b5b6349",
		RuntimeRoot: "/private/capture/runtime", PrivateRoot: "/private/capture/data",
		Kind: Interactive, ProxyPort: 18080, WebPort: 18081, DetectedVersion: EngineVersion,
	}
}

func TestLaunchPlanIsIsolatedAndKeepsNativeAuth(t *testing.T) {
	plan, err := BuildLaunchPlan(baselineConfig())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(plan.Executable) != "mitmweb" {
		t.Fatal(plan.Executable)
	}
	args := strings.Join(plan.Args, " ")
	for _, want := range []string{"--mode regular", "--listen-host 127.0.0.1", "web_host=127.0.0.1", "web_open_browser=false", "block_global=true", "ssl_insecure=false", "confdir=" + plan.ConfDir} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q", want)
		}
	}
	for _, forbidden := range []string{"web_password=", "--scripts", "sh -c", "~/.mitmproxy"} {
		if strings.Contains(args, forbidden) {
			t.Fatalf("unsafe option %q", forbidden)
		}
	}
}

func TestLaunchPlanRejectsUnsafeOrUnsupportedConfiguration(t *testing.T) {
	cases := map[string]func(*LaunchConfig){
		"runtime mismatch":        func(c *LaunchConfig) { c.DetectedVersion = "13.0.0" },
		"unverified version":      func(c *LaunchConfig) { c.DetectedVersion = "" },
		"path traversal":          func(c *LaunchConfig) { c.SessionID = "../../escape" },
		"relative runtime":        func(c *LaunchConfig) { c.RuntimeRoot = "runtime" },
		"root directory":          func(c *LaunchConfig) { c.PrivateRoot = "/" },
		"unclean root":            func(c *LaunchConfig) { c.PrivateRoot = "/private/../tmp" },
		"control character":       func(c *LaunchConfig) { c.RuntimeRoot = "/private/runtime\n" },
		"unknown worker":          func(c *LaunchConfig) { c.Kind = "shell" },
		"public binding":          func(c *LaunchConfig) { c.ListenHost = "0.0.0.0" },
		"LAN not enabled":         func(c *LaunchConfig) { c.ListenHost = "192.168.1.2" },
		"DNS binding":             func(c *LaunchConfig) { c.ListenHost = "localhost" },
		"backend conflict":        func(c *LaunchConfig) { c.ProxyPort = 8080 },
		"frontend conflict":       func(c *LaunchConfig) { c.ProxyPort = 5173 },
		"privileged port":         func(c *LaunchConfig) { c.ProxyPort = 80 },
		"port overflow":           func(c *LaunchConfig) { c.ProxyPort = 65536 },
		"same web port":           func(c *LaunchConfig) { c.WebPort = c.ProxyPort },
		"native default conflict": func(c *LaunchConfig) { c.WebPort = 8081 },
		"headless web port":       func(c *LaunchConfig) { c.Kind = Automated },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			config := baselineConfig()
			mutate(&config)
			if _, err := BuildLaunchPlan(config); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
}

func TestAutomatedWorkerDoesNotCreateSecondWebMaster(t *testing.T) {
	config := baselineConfig()
	config.Kind = Automated
	config.WebPort = 0
	plan, err := BuildLaunchPlan(config)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(plan.Executable) != "mitmdump" || strings.Contains(strings.Join(plan.Args, " "), "web_") {
		t.Fatal("automated worker must have one engine without native web options")
	}
}
