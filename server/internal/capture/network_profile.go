package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type NetworkProfile struct {
	Enabled      bool `json:"enabled"`
	DelayMS      int  `json:"delay_ms"`
	JitterMS     int  `json:"jitter_ms"`
	LossPercent  int  `json:"loss_percent"`
	UploadKbps   int  `json:"upload_kbps"`
	DownloadKbps int  `json:"download_kbps"`
}

func validateNetwork(p *NetworkProfile) error {
	if p == nil {
		return nil
	}
	if p.DelayMS < 0 || p.DelayMS > 1000 || p.JitterMS < 0 || p.JitterMS > p.DelayMS || p.LossPercent < 0 || p.LossPercent > 30 {
		return fmt.Errorf("弱网延迟为0～1000ms，抖动不能大于延迟，丢包为0～30%%")
	}
	for _, v := range []int{p.UploadKbps, p.DownloadKbps} {
		if v != 0 && (v < 64 || v > 100000) {
			return fmt.Errorf("带宽为64～100000Kbit/s，0代表不限速")
		}
	}
	if p.Enabled && p.DelayMS+p.LossPercent+p.UploadKbps+p.DownloadKbps == 0 {
		return fmt.Errorf("请至少设置一个弱网参数")
	}
	return nil
}

// Only the two ends of a newly-created session's veth pair are touched.
// Control/bridge, proxy clients, DNS and native web remain unshaped.
func networkBatch(dev string, p NetworkProfile, rate int, ingress bool, bridgePort int) string {
	lines := []string{"qdisc add dev " + dev + " root handle 1: prio bands 3 priomap 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0"}
	netem := "qdisc add dev " + dev + " parent 1:3 handle 30: netem limit 200"
	if p.DelayMS > 0 {
		netem += " delay " + strconv.Itoa(p.DelayMS) + "ms"
		if p.JitterMS > 0 {
			netem += " " + strconv.Itoa(p.JitterMS) + "ms"
		}
	}
	if p.LossPercent > 0 {
		netem += " loss " + strconv.Itoa(p.LossPercent) + "%"
	}
	if rate > 0 {
		netem += " rate " + strconv.Itoa(rate) + "kbit"
	}
	lines = append(lines, netem)
	direction, control := "sport", "dport"
	if ingress {
		direction, control = "dport", "sport"
	}
	priority := 1
	add := func(match string, band string) {
		lines = append(lines, fmt.Sprintf("filter add dev %s parent 1: protocol ip prio %d u32 %s flowid 1:%s", dev, priority, match, band))
		priority++
	}
	for _, port := range []int{18080, 18081} {
		add(fmt.Sprintf("match ip protocol 6 0xff match ip %s %d 0xffff", direction, port), "1")
	}
	add(fmt.Sprintf("match ip protocol 6 0xff match ip %s %d 0xffff", control, bridgePort), "1")
	for _, proto := range []int{6, 17} {
		add(fmt.Sprintf("match ip protocol %d 0xff match ip %s 53 0xffff", proto, control), "1")
	}
	add("match ip dst 0.0.0.0/0", "3")
	return strings.Join(lines, "\n") + "\n"
}
func (c ContainerConfig) applyNetwork(ctx context.Context, id string, p *NetworkProfile, bridgePort int) error {
	if p == nil || !p.Enabled {
		return nil
	}
	if err := validateNetwork(p); err != nil {
		return err
	}
	if !validSessionID(id) || bridgePort < 1024 || bridgePort > 65535 {
		return ErrConflict
	}
	var pid int
	for i := 0; i < 20; i++ {
		raw, err := c.command(ctx, "inspect", "--format", "{{.State.Pid}}", captureContainerName(id)).Output()
		if err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			if pid > 1 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if pid <= 1 {
		return fmt.Errorf("无法定位本会话网络命名空间")
	}
	raw, err := c.guest(ctx, "nsenter", "-t", strconv.Itoa(pid), "-n", "ip", "-j", "link", "show", "dev", "eth0").Output()
	var peer []struct {
		LinkIndex int `json:"link_index"`
	}
	if err != nil || json.Unmarshal(raw, &peer) != nil || len(peer) != 1 || peer[0].LinkIndex <= 1 {
		return fmt.Errorf("无法核对本会话veth身份")
	}
	raw, err = c.guest(ctx, "ip", "-j", "link", "show").Output()
	var links []struct {
		Index  int    `json:"ifindex"`
		Name   string `json:"ifname"`
		Master string `json:"master"`
	}
	if err != nil || json.Unmarshal(raw, &links) != nil {
		return fmt.Errorf("无法核对独立网络")
	}
	network, err := c.networkID(ctx, id)
	if err != nil {
		return err
	}
	dev := ""
	for _, link := range links {
		if link.Index == peer[0].LinkIndex && link.Master == "br-"+network[:12] && len(link.Name) < 32 && strings.HasPrefix(link.Name, "veth") {
			dev = link.Name
		}
	}
	if dev == "" {
		return fmt.Errorf("会话网络身份不匹配，不执行tc")
	}
	for _, item := range []struct {
		args  []string
		batch string
	}{
		{[]string{"nsenter", "-t", strconv.Itoa(pid), "-n", "tc", "-batch", "-"}, networkBatch("eth0", *p, p.UploadKbps, false, bridgePort)},
		{[]string{"tc", "-batch", "-"}, networkBatch(dev, *p, p.DownloadKbps, true, bridgePort)},
	} {
		command := c.guest(ctx, item.args...)
		command.Stdin = strings.NewReader(item.batch)
		if command.Run() != nil {
			return fmt.Errorf("本会话弱网设置失败，拒绝保留不完整配置")
		}
	}
	return nil
}
