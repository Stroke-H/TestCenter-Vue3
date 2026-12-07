package services

import (
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
)

const defaultPlatformLANHost = "www.inspdance.com"

type PlatformLANAddress struct {
	IP        string `json:"ip"`
	Interface string `json:"interface"`
}

// PlatformLANAddresses enumerates active physical private IPv4 addresses on this host,
// excluding virtual tunnel/bridge/peer interfaces and Clash/Mihomo Fake-IP (198.18.0.0/15).
func PlatformLANAddresses() []PlatformLANAddress {
	interfaces, _ := net.Interfaces()
	addresses := make([]PlatformLANAddress, 0, len(interfaces))
	for _, networkInterface := range interfaces {
		name := strings.ToLower(networkInterface.Name)
		if networkInterface.Flags&net.FlagUp == 0 || networkInterface.Flags&net.FlagLoopback != 0 ||
			strings.HasPrefix(name, "utun") || strings.HasPrefix(name, "bridge") ||
			strings.HasPrefix(name, "awdl") || strings.HasPrefix(name, "llw") {
			continue
		}
		interfaceAddresses, _ := networkInterface.Addrs()
		for _, address := range interfaceAddresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err != nil {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || !ip4.IsPrivate() || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
				continue
			}
			addresses = append(addresses, PlatformLANAddress{IP: ip4.String(), Interface: networkInterface.Name})
		}
	}
	sort.SliceStable(addresses, func(i, j int) bool {
		leftRank := platformInterfaceRank(addresses[i].Interface)
		rightRank := platformInterfaceRank(addresses[j].Interface)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		return addresses[i].Interface < addresses[j].Interface
	})
	return addresses
}

func platformInterfaceRank(name string) int {
	switch name {
	case "en0":
		return 0
	case "en1":
		return 1
	default:
		return 2
	}
}

func isLocalPlatformLANIP(host string) bool {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return false
	}
	for _, item := range PlatformLANAddresses() {
		if item.IP == trimmed {
			return true
		}
	}
	return false
}

func isDotLocalHost(host string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(host)), ".local")
}

// RecommendedCaptureLANHost selects a proxy-safe, LAN-reachable IPv4 host without
// breaking explicit non-.local overrides. Physical NIC IPs take precedence over
// .local mDNS names or the legacy default hostname when local NICs exist.
func RecommendedCaptureLANHost(preferredHost, requestHost string) string {
	trimmedPref := strings.TrimSpace(preferredHost)
	if isLocalPlatformLANIP(trimmedPref) {
		return trimmedPref
	}
	if reqURL, err := url.Parse("//" + strings.TrimSpace(requestHost)); err == nil {
		if reqHost := reqURL.Hostname(); isLocalPlatformLANIP(reqHost) && trimmedPref == "" {
			// When browser is accessed directly via a real NIC IP and config is legacy/.local, honor it.
			configured := platformLANHost()
			if configured == defaultPlatformLANHost || isDotLocalHost(configured) {
				return reqHost
			}
		}
	}
	addrs := PlatformLANAddresses()
	configured := platformLANHost()
	if configured != "" && configured != defaultPlatformLANHost && !isDotLocalHost(configured) {
		if ip := net.ParseIP(configured); ip == nil || isLocalPlatformLANIP(ip.String()) {
			return configured
		}
	}
	if len(addrs) > 0 {
		return addrs[0].IP
	}
	if parsed, err := url.Parse(PlatformBackendOrigin()); err == nil && parsed.Hostname() != "" {
		return parsed.Hostname()
	}
	return configured
}

func replaceOriginHost(origin, host string) string {
	parsed, err := url.Parse(strings.TrimRight(origin, "/"))
	if err != nil || host == "" {
		return origin
	}
	if port := parsed.Port(); port != "" {
		parsed.Host = net.JoinHostPort(host, port)
	} else {
		parsed.Host = host
	}
	return strings.TrimRight(parsed.String(), "/")
}

func platformLANHost() string {
	host := strings.TrimSpace(os.Getenv("TESTCENTER_LAN_HOST"))
	if host == "" {
		return defaultPlatformLANHost
	}

	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "https://")
	return strings.TrimRight(host, "/")
}

func envOrigin(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return strings.TrimRight(value, "/")
}

func PlatformFrontendOrigin() string {
	return envOrigin("TESTCENTER_FRONTEND_ORIGIN", "http://"+platformLANHost()+":5173")
}

func PlatformBackendOrigin() string {
	return envOrigin("TESTCENTER_BACKEND_ORIGIN", "http://"+platformLANHost()+":8080")
}

func PlatformFrontendURL(path string) string {
	return joinPlatformURL(PlatformFrontendOrigin(), path)
}

func PlatformBackendURL(path string) string {
	return joinPlatformURL(PlatformBackendOrigin(), path)
}

func joinPlatformURL(origin string, path string) string {
	base, err := url.Parse(strings.TrimRight(origin, "/"))
	if err != nil {
		return strings.TrimRight(origin, "/") + "/" + strings.TrimLeft(path, "/")
	}

	ref, err := url.Parse(path)
	if err != nil {
		base.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(path, "/")
		return base.String()
	}

	return base.ResolveReference(ref).String()
}
