package common

import (
	"net"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

var defaultTrustedProxyCIDRs = []string{
	"127.0.0.0/8",
	"::1",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"fc00::/7",
}

// cloudflareEdgeCIDRs are the published Cloudflare edge ranges
// (https://www.cloudflare.com/ips-v4 and /ips-v6). They are used only to
// recognise a Cloudflare hop so CF-Connecting-IP can be trusted instead of the
// edge address itself.
var cloudflareEdgeCIDRs = []string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
}

type ipRangeSet []*net.IPNet

func parseIPRangeSet(entries []string) ipRangeSet {
	ranges := make(ipRangeSet, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if ip := net.ParseIP(entry); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			ranges = append(ranges, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			ranges = append(ranges, network)
		}
	}
	return ranges
}

func (set ipRangeSet) contains(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, network := range set {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

var cloudflareEdgeRanges = parseIPRangeSet(cloudflareEdgeCIDRs)

type trustedProxyConfig struct {
	raw    string
	ranges ipRangeSet
	none   bool
}

var (
	trustedProxyMu     sync.Mutex
	trustedProxyCached *trustedProxyConfig
)

// trustedProxyEnv is a variable so tests can exercise proxy configurations
// without mutating the process environment.
var trustedProxyEnv = func() string { return os.Getenv("TRUSTED_PROXIES") }

func currentTrustedProxyConfig() *trustedProxyConfig {
	raw := strings.TrimSpace(trustedProxyEnv())
	trustedProxyMu.Lock()
	defer trustedProxyMu.Unlock()
	if trustedProxyCached != nil && trustedProxyCached.raw == raw {
		return trustedProxyCached
	}
	config := &trustedProxyConfig{raw: raw}
	switch {
	case strings.EqualFold(raw, "none"):
		config.none = true
	case raw == "":
		config.ranges = parseIPRangeSet(append(append([]string(nil), defaultTrustedProxyCIDRs...), cloudflareEdgeCIDRs...))
	default:
		config.ranges = parseIPRangeSet(strings.Split(raw, ","))
	}
	trustedProxyCached = config
	return config
}

func (config *trustedProxyConfig) trusted(ip net.IP) bool {
	if ip == nil || config.none {
		return false
	}
	return config.ranges.contains(ip)
}

func parseRemoteIP(remoteAddr string) net.IP {
	host := strings.TrimSpace(remoteAddr)
	if host == "" {
		return nil
	}
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	host = strings.Trim(host, "[]")
	return net.ParseIP(host)
}

func firstHeaderIP(value string) net.IP {
	for _, part := range strings.Split(value, ",") {
		ip := net.ParseIP(strings.TrimSpace(strings.Trim(part, `"`)))
		if ip != nil {
			return ip
		}
	}
	return nil
}

// RealClientIP resolves the originating client IP behind trusted reverse
// proxies. It honours CF-Connecting-IP when the hop is Cloudflare and walks
// X-Forwarded-For from right to left, skipping every trusted proxy. Unlike
// gin's ClientIP it never mistakes a Cloudflare edge address for the client
// when the request came through Cloudflare.
func RealClientIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	peer := parseRemoteIP(c.Request.RemoteAddr)
	if peer == nil {
		return strings.TrimSpace(c.ClientIP())
	}
	config := currentTrustedProxyConfig()
	if config.none || !config.trusted(peer) {
		return peer.String()
	}

	cfConnecting := firstHeaderIP(c.GetHeader("CF-Connecting-IP"))
	// A direct Cloudflare hop always owns CF-Connecting-IP.
	if cloudflareEdgeRanges.contains(peer) && cfConnecting != nil {
		return cfConnecting.String()
	}

	forwarded := strings.Split(c.GetHeader("X-Forwarded-For"), ",")
	for index := len(forwarded) - 1; index >= 0; index-- {
		ip := net.ParseIP(strings.TrimSpace(strings.Trim(forwarded[index], `"`)))
		if ip == nil || config.trusted(ip) {
			continue
		}
		// A trusted proxy in front of Cloudflare may forward the Cloudflare
		// edge address. The real client is in CF-Connecting-IP in that case.
		if cloudflareEdgeRanges.contains(ip) && cfConnecting != nil && !cloudflareEdgeRanges.contains(cfConnecting) {
			return cfConnecting.String()
		}
		return ip.String()
	}

	for _, header := range []string{"True-Client-IP", "CF-Connecting-IP", "X-Real-IP"} {
		if ip := firstHeaderIP(c.GetHeader(header)); ip != nil {
			if cloudflareEdgeRanges.contains(ip) {
				continue
			}
			return ip.String()
		}
	}
	return peer.String()
}

// ClientSiteDomain returns the hostname of the website that issued the request
// (Origin or Referer), or an empty string for server-side / same-site calls.
// The gateway's own hostname is never reported as the requesting site.
func ClientSiteDomain(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")), "same-origin") {
		return ""
	}
	gatewayHost := ""
	if host := strings.TrimSpace(c.Request.Host); host != "" {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		}
		gatewayHost = strings.ToLower(strings.Trim(host, "[]"))
	}

	for _, candidate := range []string{c.GetHeader("Origin"), c.GetHeader("Referer")} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.EqualFold(candidate, "null") {
			continue
		}
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Hostname() == "" {
			continue
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "" && scheme != "http" && scheme != "https" {
			continue
		}
		hostname := strings.ToLower(parsed.Hostname())
		if hostname == gatewayHost {
			continue
		}
		return hostname
	}
	return ""
}
