package capture

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

var networkIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (c ContainerConfig) guest(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/opt/homebrew/bin/colima", append([]string{"ssh", "--profile", "testcenter-capture", "--", "sudo"}, args...)...)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	// Preserve the existing host tool identity, not arbitrary API/SSH/cloud env.
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "HOME=") || strings.HasPrefix(entry, "USER=") || strings.HasPrefix(entry, "LOGNAME=") || strings.HasPrefix(entry, "TMPDIR=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	return cmd
}
func (c ContainerConfig) networkID(ctx context.Context, id string) (string, error) {
	if !validSessionID(id) {
		return "", ErrNotFound
	}
	raw, err := c.command(ctx, "network", "inspect", "--format", "{{.Id}}", captureContainerName(id)).Output()
	value := strings.TrimSpace(string(raw))
	if err != nil || !networkIDPattern.MatchString(value) {
		return "", fmt.Errorf("隔离网络身份不可用")
	}
	return value, nil
}
func firewallScript(network string, ports []int, addresses []string) (string, error) {
	if !networkIDPattern.MatchString(network) {
		return "", ErrConflict
	}
	chain := "TC_CAP_" + network[:12]
	device := "br-" + network[:12]
	lines := []string{"*filter", ":" + chain + " - [0:0]", "-A " + chain + " -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN"}
	for _, port := range ports {
		if port < 1024 || port > 65535 {
			return "", ErrConflict
		}
		lines = append(lines, fmt.Sprintf("-A %s -d 192.168.5.2/32 -p tcp --dport %d -j RETURN", chain, port))
	}
	lines = append(lines, "-A "+chain+" -d 192.168.5.2/32 -p udp --dport 53 -j RETURN", "-A "+chain+" -d 192.168.5.2/32 -p tcp --dport 53 -j RETURN")
	unique := map[string]bool{"192.168.5.2": true}
	for _, address := range addresses {
		ip := net.ParseIP(address)
		if ip == nil || ip.To4() == nil {
			return "", ErrConflict
		}
		unique[ip.String()] = true
	}
	names := []string{}
	for ip := range unique {
		names = append(names, ip)
	}
	sort.Strings(names)
	for _, ip := range names {
		lines = append(lines, "-A "+chain+" -d "+ip+"/32 -j REJECT")
	}
	lines = append(lines, "-A "+chain+" -j RETURN", "-I DOCKER-USER 1 -i "+device+" -j "+chain, "-I INPUT 1 -i "+device+" -m conntrack --ctstate NEW -j REJECT", "COMMIT", "")
	return strings.Join(lines, "\n"), nil
}
func (c ContainerConfig) isolateNetwork(ctx context.Context, id string, ports []int) error {
	network, err := c.networkID(ctx, id)
	if err != nil {
		return err
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	hosts := []string{}
	for _, address := range addresses {
		ip, _, e := net.ParseCIDR(address.String())
		if e == nil && ip.To4() != nil && !ip.IsLoopback() {
			hosts = append(hosts, ip.String())
		}
	}
	script, err := firewallScript(network, ports, hosts)
	if err != nil {
		return err
	}
	cmd := c.guest(ctx, "iptables-restore", "--wait", "5", "--noflush")
	cmd.Stdin = strings.NewReader(script)
	if cmd.Run() != nil {
		return fmt.Errorf("隔离网络规则未就绪，拒绝启动原生可执行会话")
	}
	return nil
}
func (c ContainerConfig) detachNetwork(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	network, err := c.networkID(ctx, id)
	if err != nil {
		return
	}
	chain, device := "TC_CAP_"+network[:12], "br-"+network[:12]
	_ = c.command(ctx, "network", "disconnect", "--force", captureContainerName(id), captureContainerName(id)).Run()
	script := fmt.Sprintf("*filter\n-D DOCKER-USER -i %s -j %s\n-D INPUT -i %s -m conntrack --ctstate NEW -j REJECT\n-F %s\n-X %s\nCOMMIT\n", device, chain, device, chain, chain)
	cmd := c.guest(ctx, "iptables-restore", "--wait", "5", "--noflush")
	cmd.Stdin = strings.NewReader(script)
	_ = cmd.Run()
	_ = c.command(ctx, "network", "rm", captureContainerName(id)).Run()
}
