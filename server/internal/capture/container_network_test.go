package capture

import (
	"strings"
	"testing"
)

func TestContainerFirewallOnlyTargetsOwnBridgeAndCurrentHostIPs(t *testing.T) {
	raw, err := firewallScript(strings.Repeat("a", 64), []int{18088}, []string{"172.16.1.1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"br-aaaaaaaaaaaa", "-d 192.168.5.2/32 -p tcp --dport 18088 -j RETURN", "-d 172.16.1.1/32 -j REJECT", "--ctstate ESTABLISHED,RELATED", "-I INPUT 1 -i br-aaaaaaaaaaaa"} {
		if !strings.Contains(raw, want) {
			t.Fatal("missing network boundary", want)
		}
	}
	if strings.Contains(raw, "-F INPUT") || strings.Contains(raw, "-F DOCKER-USER") {
		t.Fatal("global firewall was flushed")
	}
	if _, err = firewallScript("bad; command", []int{18088}, nil); err == nil {
		t.Fatal("untrusted network identity accepted")
	}
	if _, err = firewallScript(strings.Repeat("a", 64), []int{22}, nil); err == nil {
		t.Fatal("privileged host port accepted")
	}
}
