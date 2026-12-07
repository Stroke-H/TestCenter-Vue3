// Package capture defines the isolated capture worker contract. It has no init
// hooks, database migrations, listeners or process-start side effects.
package capture

import (
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const EngineVersion = "12.3.1"
const ContractVersion = 1

type WorkerKind string

const (
	Interactive WorkerKind = "interactive"
	Automated   WorkerKind = "automated"
)

var sessionIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func validSessionID(value string) bool { return sessionIDPattern.MatchString(value) }

// LaunchConfig is deliberately not an arbitrary argv, shell, addon or options
// endpoint. Native advanced configuration will need a separate audited adapter.
type LaunchConfig struct {
	SessionID       string
	RuntimeRoot     string
	PrivateRoot     string
	Kind            WorkerKind
	ListenHost      string
	ProxyPort       int
	WebPort         int
	DetectedVersion string
}

// LaunchPlan only describes a future launch. Building it creates no files, CA,
// listeners or subprocesses. The eventual executor must verify trusted runtime
// ownership, symlinks, directory permissions and port availability again.
type LaunchPlan struct {
	Executable string
	Args       []string
	SessionDir string
	ConfDir    string
}

func ValidateEngineVersion(version string) error {
	if strings.TrimSpace(version) != EngineVersion {
		return fmt.Errorf("capture requires mitmproxy %s; runtime version is incompatible", EngineVersion)
	}
	return nil
}

func safeRoot(value string) bool {
	return filepath.IsAbs(value) && filepath.Clean(value) != string(filepath.Separator) &&
		!strings.ContainsAny(value, "\x00\r\n") && filepath.Clean(value) == value
}

func usablePort(value int) bool {
	// Keep the existing frontend/backend and the common native-web default free.
	return value >= 1024 && value <= 65535 && value != 5173 && value != 8080 && value != 8081
}

func BuildLaunchPlan(config LaunchConfig) (LaunchPlan, error) {
	if err := ValidateEngineVersion(config.DetectedVersion); err != nil {
		return LaunchPlan{}, err
	}
	if !validSessionID(config.SessionID) {
		return LaunchPlan{}, fmt.Errorf("invalid capture session ID")
	}
	if !safeRoot(config.RuntimeRoot) || !safeRoot(config.PrivateRoot) {
		return LaunchPlan{}, fmt.Errorf("capture roots must be clean absolute non-root paths")
	}
	if config.Kind != Interactive && config.Kind != Automated {
		return LaunchPlan{}, fmt.Errorf("unsupported worker kind")
	}
	if config.ListenHost == "" {
		config.ListenHost = "127.0.0.1"
	}
	ip := net.ParseIP(config.ListenHost)
	if ip == nil || !ip.IsLoopback() {
		return LaunchPlan{}, fmt.Errorf("baseline capture only permits a loopback proxy listener; LAN pairing is not enabled")
	}
	if !usablePort(config.ProxyPort) {
		return LaunchPlan{}, fmt.Errorf("invalid or reserved proxy port")
	}
	if config.Kind == Interactive && (!usablePort(config.WebPort) || config.WebPort == config.ProxyPort) {
		return LaunchPlan{}, fmt.Errorf("native web port must be valid, unreserved and distinct from proxy port")
	}
	if config.Kind == Automated && config.WebPort != 0 {
		return LaunchPlan{}, fmt.Errorf("automated worker cannot expose a native web listener")
	}
	tool := "mitmdump"
	if config.Kind == Interactive {
		tool = "mitmweb"
	}
	plan := LaunchPlan{
		Executable: filepath.Join(config.RuntimeRoot, "bin", tool),
		SessionDir: filepath.Join(config.PrivateRoot, "sessions", config.SessionID),
	}
	plan.ConfDir = filepath.Join(plan.SessionDir, "conf")
	plan.Args = []string{
		"--mode", "regular", "--listen-host", config.ListenHost,
		"--listen-port", strconv.Itoa(config.ProxyPort),
		"--set", "confdir=" + plan.ConfDir,
		"--set", "block_global=true",
		"--set", "ssl_insecure=false",
	}
	if config.Kind == Interactive {
		// Native authentication stays enabled. Do not put a password/token in argv.
		plan.Args = append(plan.Args,
			"--set", "web_host=127.0.0.1", "--set", "web_port="+strconv.Itoa(config.WebPort),
			"--set", "web_open_browser=false")
	}
	return plan, nil
}
