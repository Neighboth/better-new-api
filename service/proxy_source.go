package service

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// Public inventory feeds keep the proxy pool supplied with maintained lists.
// A GitHub source only contributes when its own file was committed within
// proxySourceFreshnessWindow, so an abandoned repository can never keep
// feeding dead proxies. Live API sources have no history to check, so they
// are validated by parsing instead and cooled down after repeated failures.
const (
	proxySourceRefreshInterval = time.Hour
	proxySourceInitialDelay    = time.Minute
	proxySourceFreshnessWindow = 72 * time.Hour
	proxySourceMaxConcurrency  = 4
	proxySourceBatchSize       = 500
	proxySourceMetadataBytes   = 4 << 20 // Atom feeds and individual JSON API pages only.
	proxySourceFetchTimeout    = 2 * time.Minute
	proxySourceFailureLimit    = 3
	proxySourceFailureCooldown = 6 * time.Hour
)

// ProxySourceFormat selects how a source body is decoded.
const (
	ProxySourceFormatList    = "list"
	ProxySourceFormatGeonode = "geonode"
)

// ProxySource is one public inventory feed. Feed is the GitHub commits Atom
// feed of the same file and acts as the freshness gate.
type ProxySource struct {
	Name     string
	URL      string
	Format   string
	Feed     string
	Scheme   string // Transport fallback for bare endpoints.
	Protocol string // Contract-known protocol; empty means mixed/unspecified.
}

// githubProxySource derives the per-file commits feed of a raw GitHub URL so
// every GitHub list is gated by its own commit history.
func githubProxySource(name, rawURL string) ProxySource {
	protocol := proxySourceProtocol(name)
	scheme := protocol
	if scheme == "" {
		scheme = "http"
	}
	return ProxySource{Name: name, URL: rawURL, Format: ProxySourceFormatList, Feed: githubCommitsFeedURL(rawURL), Scheme: scheme, Protocol: protocol}
}

// A bare endpoint still uses HTTP as its dialing fallback, but that fallback
// is not displayed as a known protocol.
func proxySourceProtocol(sourceName string) string {
	for _, token := range strings.FieldsFunc(strings.ToLower(sourceName), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}) {
		switch token {
		case "http", "https", "socks4", "socks5":
			return token
		}
	}
	return ""
}

func githubCommitsFeedURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(parsed.Host, "raw.githubusercontent.com") {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	branchPath := strings.Join(parts[3:], "/")
	return "https://github.com/" + parts[0] + "/" + parts[1] + "/commits/" + parts[2] + "/" + branchPath + ".atom"
}

// DefaultProxySources is the built-in inventory: maintained public GitHub
// lists plus public proxy APIs outside GitHub. Every URL here was reachable
// when the list was written; a source that stops working is cooled down
// instead of blocking the rest of the sweep.
func DefaultProxySources() []ProxySource {
	sources := []ProxySource{
		githubProxySource("TheSpeedX/PROXY-List http", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt"),
		githubProxySource("TheSpeedX/PROXY-List socks4", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks4.txt"),
		githubProxySource("TheSpeedX/PROXY-List socks5", "https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks5.txt"),
		githubProxySource("monosans/proxy-list http", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt"),
		githubProxySource("monosans/proxy-list socks4", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks4.txt"),
		githubProxySource("monosans/proxy-list socks5", "https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks5.txt"),
		githubProxySource("proxifly/free-proxy-list http", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/http/data.txt"),
		githubProxySource("proxifly/free-proxy-list https", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/https/data.txt"),
		githubProxySource("proxifly/free-proxy-list socks4", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/socks4/data.txt"),
		githubProxySource("proxifly/free-proxy-list socks5", "https://raw.githubusercontent.com/proxifly/free-proxy-list/main/proxies/protocols/socks5/data.txt"),
		githubProxySource("jetkai/proxy-list http", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-http.txt"),
		githubProxySource("jetkai/proxy-list https", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-https.txt"),
		githubProxySource("jetkai/proxy-list socks4", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-socks4.txt"),
		githubProxySource("jetkai/proxy-list socks5", "https://raw.githubusercontent.com/jetkai/proxy-list/master/online-proxies/txt/proxies-socks5.txt"),
		githubProxySource("roosterkid/openproxylist https", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/HTTPS_RAW.txt"),
		githubProxySource("roosterkid/openproxylist socks4", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/SOCKS4_RAW.txt"),
		githubProxySource("roosterkid/openproxylist socks5", "https://raw.githubusercontent.com/roosterkid/openproxylist/master/SOCKS5_RAW.txt"),
		githubProxySource("MuRongPIG/Proxy-Master http", "https://raw.githubusercontent.com/MuRongPIG/Proxy-Master/main/http.txt"),
		githubProxySource("MuRongPIG/Proxy-Master socks5", "https://raw.githubusercontent.com/MuRongPIG/Proxy-Master/main/socks5.txt"),
		githubProxySource("6yyn/free-proxy-list http", "https://raw.githubusercontent.com/6yyn/free-proxy-list/main/http.txt"),
		githubProxySource("6yyn/free-proxy-list https", "https://raw.githubusercontent.com/6yyn/free-proxy-list/main/https.txt"),
		githubProxySource("6yyn/free-proxy-list proxies", "https://raw.githubusercontent.com/6yyn/free-proxy-list/main/proxies.txt"),
		githubProxySource("ALIILAPRO/Proxy http", "https://raw.githubusercontent.com/ALIILAPRO/Proxy/main/http.txt"),
		githubProxySource("ALIILAPRO/Proxy socks4", "https://raw.githubusercontent.com/ALIILAPRO/Proxy/main/socks4.txt"),
		githubProxySource("ALIILAPRO/Proxy socks5", "https://raw.githubusercontent.com/ALIILAPRO/Proxy/main/socks5.txt"),
		githubProxySource("Bes-js/public-proxy-list proxies", "https://raw.githubusercontent.com/Bes-js/public-proxy-list/main/proxies.txt"),
		githubProxySource("dpangestuw/Free-Proxy All_proxies", "https://raw.githubusercontent.com/dpangestuw/Free-Proxy/main/All_proxies.txt"),
		githubProxySource("dpangestuw/Free-Proxy http_proxies", "https://raw.githubusercontent.com/dpangestuw/Free-Proxy/main/http_proxies.txt"),
		githubProxySource("dpangestuw/Free-Proxy socks4_proxies", "https://raw.githubusercontent.com/dpangestuw/Free-Proxy/main/socks4_proxies.txt"),
		githubProxySource("dpangestuw/Free-Proxy socks5_proxies", "https://raw.githubusercontent.com/dpangestuw/Free-Proxy/main/socks5_proxies.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/all", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/all.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/AU", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/AU.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/BR", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/BR.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/CA", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/CA.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/ES", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/ES.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/ID", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/ID.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/IL", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/IL.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/IN", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/IN.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/JP", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/JP.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/KR", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/KR.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/MX", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/MX.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/TR", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/TR.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/countries/US", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/countries/US.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/http", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/http.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/socks4", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/socks4.txt"),
		githubProxySource("FusionProxies/free-proxy-list proxies/socks5", "https://raw.githubusercontent.com/FusionProxies/free-proxy-list/main/proxies/socks5.txt"),
		githubProxySource("gproxynet/free-proxy-list all", "https://raw.githubusercontent.com/gproxynet/free-proxy-list/main/all.txt"),
		githubProxySource("gproxynet/free-proxy-list http", "https://raw.githubusercontent.com/gproxynet/free-proxy-list/main/http.txt"),
		githubProxySource("gproxynet/free-proxy-list socks4", "https://raw.githubusercontent.com/gproxynet/free-proxy-list/main/socks4.txt"),
		githubProxySource("gproxynet/free-proxy-list socks5", "https://raw.githubusercontent.com/gproxynet/free-proxy-list/main/socks5.txt"),
		githubProxySource("hproxy-com/free-proxy-list all", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/all.txt"),
		githubProxySource("hproxy-com/free-proxy-list anonymous", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/anonymous.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/AU", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/AU.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/BR", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/BR.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/CA", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/CA.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/DE", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/DE.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/ID", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/ID.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/IL", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/IL.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/IN", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/IN.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/JP", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/JP.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/MX", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/MX.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/SG", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/SG.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/US", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/US.txt"),
		githubProxySource("hproxy-com/free-proxy-list by-country/ZA", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/by-country/ZA.txt"),
		githubProxySource("hproxy-com/free-proxy-list elite", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/elite.txt"),
		githubProxySource("hproxy-com/free-proxy-list fast", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/fast.txt"),
		githubProxySource("hproxy-com/free-proxy-list http", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/http.txt"),
		githubProxySource("hproxy-com/free-proxy-list https", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/https.txt"),
		githubProxySource("hproxy-com/free-proxy-list live", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/live.txt"),
		githubProxySource("hproxy-com/free-proxy-list socks4", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/socks4.txt"),
		githubProxySource("hproxy-com/free-proxy-list socks5", "https://raw.githubusercontent.com/hproxy-com/free-proxy-list/main/socks5.txt"),
		githubProxySource("iplocate/free-proxy-list all-proxies", "https://raw.githubusercontent.com/iplocate/free-proxy-list/main/all-proxies.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/al/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/al/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ar/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ar/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/au/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/au/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/bd/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/bd/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/bg/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/bg/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/br/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/br/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ca/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ca/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ch/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ch/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/cl/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/cl/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/cm/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/cm/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/cn/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/cn/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/co/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/co/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/de/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/de/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/do/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/do/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ec/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ec/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/eg/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/eg/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/es/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/es/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/fi/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/fi/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/fr/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/fr/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/gb/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/gb/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/gt/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/gt/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/hk/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/hk/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/hu/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/hu/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/id/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/id/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/in/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/in/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/iq/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/iq/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ir/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ir/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/it/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/it/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/jp/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/jp/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ke/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ke/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/kh/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/kh/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/kr/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/kr/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ly/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ly/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/mk/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/mk/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/mx/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/mx/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/my/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/my/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ne/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ne/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ng/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ng/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/nl/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/nl/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/np/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/np/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/pe/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/pe/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ph/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ph/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/pk/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/pk/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/pl/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/pl/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ru/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ru/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/se/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/se/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/sg/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/sg/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/sy/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/sy/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/th/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/th/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/tr/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/tr/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ua/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ua/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/us/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/us/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/ve/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/ve/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/vn/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/vn/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/za/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/za/all.txt"),
		githubProxySource("litportnet/free-proxy-list proxies/countries/zw/all", "https://raw.githubusercontent.com/litportnet/free-proxy-list/main/proxies/countries/zw/all.txt"),
		githubProxySource("MADEVAL/free-proxy-list anonymous", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/anonymous.txt"),
		githubProxySource("MADEVAL/free-proxy-list elite", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/elite.txt"),
		githubProxySource("MADEVAL/free-proxy-list http", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/http.txt"),
		githubProxySource("MADEVAL/free-proxy-list https", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/https.txt"),
		githubProxySource("MADEVAL/free-proxy-list mix", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/mix.txt"),
		githubProxySource("MADEVAL/free-proxy-list socks4", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/socks4.txt"),
		githubProxySource("MADEVAL/free-proxy-list socks5", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/socks5.txt"),
		githubProxySource("MADEVAL/free-proxy-list transparent", "https://raw.githubusercontent.com/MADEVAL/free-proxy-list/main/transparent.txt"),
		githubProxySource("maximilianfeix/free-proxy-list all", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/all.txt"),
		githubProxySource("maximilianfeix/free-proxy-list elite", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/elite.txt"),
		githubProxySource("maximilianfeix/free-proxy-list http", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/http.txt"),
		githubProxySource("maximilianfeix/free-proxy-list https", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/https.txt"),
		githubProxySource("maximilianfeix/free-proxy-list socks4", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/socks4.txt"),
		githubProxySource("maximilianfeix/free-proxy-list socks5", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/socks5.txt"),
		githubProxySource("maximilianfeix/free-proxy-list stable", "https://raw.githubusercontent.com/maximilianfeix/free-proxy-list/main/stable.txt"),
		githubProxySource("MrMarble/proxy-list http", "https://raw.githubusercontent.com/MrMarble/proxy-list/main/http.txt"),
		githubProxySource("MrMarble/proxy-list https", "https://raw.githubusercontent.com/MrMarble/proxy-list/main/https.txt"),
		githubProxySource("MrMarble/proxy-list socks4", "https://raw.githubusercontent.com/MrMarble/proxy-list/main/socks4.txt"),
		githubProxySource("MrMarble/proxy-list socks5", "https://raw.githubusercontent.com/MrMarble/proxy-list/main/socks5.txt"),
		githubProxySource("mzyui/proxy-list all", "https://raw.githubusercontent.com/mzyui/proxy-list/main/all.txt"),
		githubProxySource("mzyui/proxy-list http", "https://raw.githubusercontent.com/mzyui/proxy-list/main/http.txt"),
		githubProxySource("mzyui/proxy-list socks4", "https://raw.githubusercontent.com/mzyui/proxy-list/main/socks4.txt"),
		githubProxySource("mzyui/proxy-list socks5", "https://raw.githubusercontent.com/mzyui/proxy-list/main/socks5.txt"),
		githubProxySource("nguyenduytan/NDT-Proxy-Scraper http", "https://raw.githubusercontent.com/nguyenduytan/NDT-Proxy-Scraper/main/http.txt"),
		githubProxySource("nguyenduytan/NDT-Proxy-Scraper socks4", "https://raw.githubusercontent.com/nguyenduytan/NDT-Proxy-Scraper/main/socks4.txt"),
		githubProxySource("nguyenduytan/NDT-Proxy-Scraper socks5", "https://raw.githubusercontent.com/nguyenduytan/NDT-Proxy-Scraper/main/socks5.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/all", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/all.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/elite", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/elite.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/http", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/http.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/https", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/https.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/socks4", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/socks4.txt"),
		githubProxySource("proxmint/free-proxy-list proxies/socks5", "https://raw.githubusercontent.com/proxmint/free-proxy-list/main/proxies/socks5.txt"),
		githubProxySource("ProxyScraper/ProxyScraper http", "https://raw.githubusercontent.com/ProxyScraper/ProxyScraper/main/http.txt"),
		githubProxySource("ProxyScraper/ProxyScraper socks4", "https://raw.githubusercontent.com/ProxyScraper/ProxyScraper/main/socks4.txt"),
		githubProxySource("ProxyScraper/ProxyScraper socks5", "https://raw.githubusercontent.com/ProxyScraper/ProxyScraper/main/socks5.txt"),
		githubProxySource("rix4uni/fresh-proxy-list proxylist", "https://raw.githubusercontent.com/rix4uni/fresh-proxy-list/main/proxylist.txt"),
		githubProxySource("SoliSpirit/proxy-list http", "https://raw.githubusercontent.com/SoliSpirit/proxy-list/main/http.txt"),
		githubProxySource("SoliSpirit/proxy-list https", "https://raw.githubusercontent.com/SoliSpirit/proxy-list/main/https.txt"),
		githubProxySource("SoliSpirit/proxy-list socks4", "https://raw.githubusercontent.com/SoliSpirit/proxy-list/main/socks4.txt"),
		githubProxySource("SoliSpirit/proxy-list socks5", "https://raw.githubusercontent.com/SoliSpirit/proxy-list/main/socks5.txt"),
		githubProxySource("solproxy/sol-free-proxy-list all", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/all.txt"),
		githubProxySource("solproxy/sol-free-proxy-list datacenter", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/datacenter.txt"),
		githubProxySource("solproxy/sol-free-proxy-list http", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/http.txt"),
		githubProxySource("solproxy/sol-free-proxy-list https", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/https.txt"),
		githubProxySource("solproxy/sol-free-proxy-list mobile", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/mobile.txt"),
		githubProxySource("solproxy/sol-free-proxy-list residential", "https://raw.githubusercontent.com/solproxy/sol-free-proxy-list/main/residential.txt"),
		githubProxySource("stormsia/proxy-list http", "https://raw.githubusercontent.com/stormsia/proxy-list/main/http.txt"),
		githubProxySource("stormsia/proxy-list socks5", "https://raw.githubusercontent.com/stormsia/proxy-list/main/socks5.txt"),
		githubProxySource("stormsia/proxy-list working_proxies", "https://raw.githubusercontent.com/stormsia/proxy-list/main/working_proxies.txt"),
		githubProxySource("sunny9577/proxy-scraper proxies", "https://raw.githubusercontent.com/sunny9577/proxy-scraper/master/proxies.txt"),
		githubProxySource("themiralay/Proxy-List-World data", "https://raw.githubusercontent.com/themiralay/Proxy-List-World/master/data.txt"),
		githubProxySource("TuanMinPay/live-proxy all", "https://raw.githubusercontent.com/TuanMinPay/live-proxy/master/all.txt"),
		githubProxySource("TuanMinPay/live-proxy http", "https://raw.githubusercontent.com/TuanMinPay/live-proxy/master/http.txt"),
		githubProxySource("TuanMinPay/live-proxy socks4", "https://raw.githubusercontent.com/TuanMinPay/live-proxy/master/socks4.txt"),
		githubProxySource("TuanMinPay/live-proxy socks5", "https://raw.githubusercontent.com/TuanMinPay/live-proxy/master/socks5.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_anonymous", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_anonymous.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_elite", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_elite.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_proxies", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_proxies.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_ssl", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_ssl.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_ssl_elite", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_ssl_elite.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List all_transparent", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/all_transparent.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_all", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_all.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_anonymous", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_anonymous.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_elite", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_elite.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_nossl", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_nossl.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_ssl", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_ssl.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_ssl_anonymous", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_ssl_anonymous.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_ssl_elite", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_ssl_elite.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List http_transparent", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/http_transparent.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List socks4_all", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/socks4_all.txt"),
		githubProxySource("VPSLabCloud/VPSLab-Free-Proxy-List socks5_all", "https://raw.githubusercontent.com/VPSLabCloud/VPSLab-Free-Proxy-List/main/socks5_all.txt"),
		githubProxySource("watchttvv/free-proxy-list proxy", "https://raw.githubusercontent.com/watchttvv/free-proxy-list/main/proxy.txt"),
		githubProxySource("xyzs996/free-proxy-health-list all", "https://raw.githubusercontent.com/xyzs996/free-proxy-health-list/main/all.txt"),
		githubProxySource("xyzs996/free-proxy-health-list http", "https://raw.githubusercontent.com/xyzs996/free-proxy-health-list/main/http.txt"),
		githubProxySource("xyzs996/free-proxy-health-list https", "https://raw.githubusercontent.com/xyzs996/free-proxy-health-list/main/https.txt"),
		githubProxySource("xyzs996/free-proxy-health-list socks4", "https://raw.githubusercontent.com/xyzs996/free-proxy-health-list/main/socks4.txt"),
		githubProxySource("xyzs996/free-proxy-health-list socks5", "https://raw.githubusercontent.com/xyzs996/free-proxy-health-list/main/socks5.txt"),
		{Name: "ProxyScrape http", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=http&timeout=10000&country=all&ssl=all&anonymity=all", Format: ProxySourceFormatList},
		{Name: "ProxyScrape socks5", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&timeout=10000&country=all", Format: ProxySourceFormatList},
		{Name: "Proxy List Download http", URL: "https://www.proxy-list.download/api/v1/get?type=http", Format: ProxySourceFormatList},
		{Name: "Proxy List Download socks5", URL: "https://www.proxy-list.download/api/v1/get?type=socks5", Format: ProxySourceFormatList},
		{Name: "Geonode http", URL: "https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=http", Format: ProxySourceFormatGeonode},
		{Name: "OpenProxyList http", URL: "https://api.openproxylist.xyz/http.txt", Format: ProxySourceFormatList},
		{Name: "ProxyScrape https", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=https&timeout=10000&country=all&ssl=all&anonymity=all", Format: ProxySourceFormatList},
		{Name: "ProxyScrape socks4", URL: "https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks4&timeout=10000&country=all", Format: ProxySourceFormatList},
		{Name: "Proxy List Download https", URL: "https://www.proxy-list.download/api/v1/get?type=https", Format: ProxySourceFormatList},
		{Name: "Proxy List Download socks4", URL: "https://www.proxy-list.download/api/v1/get?type=socks4", Format: ProxySourceFormatList},
		{Name: "Geonode https", URL: "https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=https", Format: ProxySourceFormatGeonode},
		{Name: "Geonode socks4", URL: "https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=socks4", Format: ProxySourceFormatGeonode},
		{Name: "Geonode socks5", URL: "https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=socks5", Format: ProxySourceFormatGeonode},
		{Name: "OpenProxyList https", URL: "https://api.openproxylist.xyz/https.txt", Format: ProxySourceFormatList},
		{Name: "OpenProxyList socks4", URL: "https://api.openproxylist.xyz/socks4.txt", Format: ProxySourceFormatList},
		{Name: "OpenProxyList socks5", URL: "https://api.openproxylist.xyz/socks5.txt", Format: ProxySourceFormatList},
	}
	for i := range sources {
		if sources[i].Protocol == "" {
			sources[i].Protocol = proxySourceProtocol(sources[i].Name)
		}
		if sources[i].Scheme == "" {
			sources[i].Scheme = sources[i].Protocol
			if sources[i].Scheme == "" {
				sources[i].Scheme = "http"
			}
		}
	}
	return sources
}

// ProxySourceRefreshResult is the audit summary of one sweep.
type ProxySourceRefreshResult struct {
	Sources    int      `json:"sources"`
	Fresh      int      `json:"fresh"`
	Stale      int      `json:"stale"`
	Failed     int      `json:"failed"`
	CooledDown int      `json:"cooled_down"`
	Candidates int      `json:"candidates"`
	Added      int      `json:"added"`
	Removed    int      `json:"removed"`
	Skipped    bool     `json:"skipped"`
	Errors     []string `json:"errors,omitempty"`
	StartedAt  int64    `json:"started_at"`
	FinishedAt int64    `json:"finished_at"`
}

type proxySourceOutcomeState int

const (
	proxySourceStateFresh proxySourceOutcomeState = iota
	proxySourceStateStale
	proxySourceStateFailed
	proxySourceStateCooledDown
	proxySourceStateAborted
)

type proxySourceOutcome struct {
	source ProxySource
	state  proxySourceOutcomeState
	path   string // private disk spool; never retain an entire list in memory
	err    error
}

// proxySourceFetch is a test seam: unit tests never touch the network.
var proxySourceFetch = fetchProxySourceURL

// proxySourceInventory is the configured source list. Tests swap it to run a
// small fixture set instead of the public defaults.
var proxySourceInventory = DefaultProxySources

func fetchProxySourceURL(ctx context.Context, rawURL string, consume func(io.Reader) error) (int, error) {
	reqCtx, cancel := context.WithTimeout(ctx, proxySourceFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "new-api-proxy-inventory/1.0")
	resp, err := DoProviderRequest(&http.Client{}, req)
	if err != nil {
		var limited *WebRateLimitError
		if errors.As(err, &limited) {
			return http.StatusTooManyRequests, limited
		}
		return 0, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, consume(resp.Body)
}

type proxySourceAtomFeed struct {
	Entries []struct {
		Updated string `xml:"updated"`
	} `xml:"entry"`
}

// proxySourceFresh reports whether the newest commit in the feed is inside
// the freshness window.
func proxySourceFresh(feed []byte, now time.Time) (bool, time.Time) {
	var parsed proxySourceAtomFeed
	if err := xml.Unmarshal(feed, &parsed); err != nil {
		return false, time.Time{}
	}
	var newest time.Time
	for _, entry := range parsed.Entries {
		commit, err := time.Parse(time.RFC3339, entry.Updated)
		if err != nil {
			continue
		}
		if commit.After(newest) {
			newest = commit
		}
	}
	if newest.IsZero() {
		return false, time.Time{}
	}
	return !newest.Before(now.Add(-proxySourceFreshnessWindow)), newest
}

// proxySourceFailure tracks consecutive failures so a dead endpoint is tried
// once per cooldown instead of on every sweep.
type proxySourceFailure struct {
	count int
	until time.Time
}

var proxySourceFailures = struct {
	sync.Mutex
	entries map[string]proxySourceFailure
}{entries: make(map[string]proxySourceFailure)}

func proxySourceCooledDown(name string, now time.Time) bool {
	proxySourceFailures.Lock()
	defer proxySourceFailures.Unlock()
	failure, ok := proxySourceFailures.entries[name]
	return ok && failure.count >= proxySourceFailureLimit && now.Before(failure.until)
}

func proxySourceRecordOutcome(name string, failed bool, now time.Time) {
	proxySourceFailures.Lock()
	defer proxySourceFailures.Unlock()
	if !failed {
		delete(proxySourceFailures.entries, name)
		return
	}
	failure := proxySourceFailures.entries[name]
	failure.count++
	if failure.count >= proxySourceFailureLimit {
		failure.until = now.Add(proxySourceFailureCooldown)
	}
	proxySourceFailures.entries[name] = failure
}

func loadProxySource(ctx context.Context, source ProxySource, now time.Time, aborted *atomic.Bool) proxySourceOutcome {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if proxySourceCooledDown(source.Name, now) {
		return proxySourceOutcome{source: source, state: proxySourceStateCooledDown}
	}
	if source.Feed != "" {
		var feed []byte
		status, err := proxySourceFetch(ctx, source.Feed, func(reader io.Reader) error {
			var err error
			feed, err = io.ReadAll(io.LimitReader(reader, proxySourceMetadataBytes+1))
			if len(feed) > proxySourceMetadataBytes {
				return errors.New("commits feed exceeds metadata size limit")
			}
			return err
		})
		if status == http.StatusTooManyRequests {
			aborted.Store(true)
		}
		if err != nil || status != http.StatusOK {
			proxySourceRecordOutcome(source.Name, true, now)
			if err == nil {
				err = fmt.Errorf("commits feed returned HTTP %d", status)
			}
			return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
		}
		if fresh, _ := proxySourceFresh(feed, now); !fresh {
			proxySourceRecordOutcome(source.Name, false, now)
			return proxySourceOutcome{source: source, state: proxySourceStateStale}
		}
	}
	if aborted.Load() {
		return proxySourceOutcome{source: source, state: proxySourceStateAborted}
	}
	file, err := os.CreateTemp("", "new-api-proxy-source-*")
	if err != nil {
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
	}
	path := file.Name()
	complete := false
	defer func() {
		_ = file.Close()
		if !complete {
			_ = os.Remove(path)
		}
	}()
	writer := bufio.NewWriter(file)
	count := 0
	emit := func(entry string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := writer.WriteString(entry + "\n"); err != nil {
			return err
		}
		count++
		return nil
	}
	rawURL := source.URL
	page := 1
	for {
		if err := ctx.Err(); err != nil {
			return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
		}
		if aborted.Load() {
			return proxySourceOutcome{source: source, state: proxySourceStateAborted}
		}
		var next bool
		status, fetchErr := proxySourceFetch(ctx, rawURL, func(reader io.Reader) error {
			if source.Format == ProxySourceFormatGeonode {
				var err error
				next, err = streamGeonodeProxySource(reader, page, emit)
				return err
			}
			return streamProxyList(ctx, reader, source.Scheme, emit)
		})
		if status == http.StatusTooManyRequests {
			aborted.Store(true)
		}
		if fetchErr != nil || status != http.StatusOK {
			proxySourceRecordOutcome(source.Name, true, now)
			if fetchErr == nil {
				fetchErr = fmt.Errorf("list returned HTTP %d", status)
			}
			return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: fetchErr}
		}
		if !next {
			break
		}
		page++
		u, err := url.Parse(source.URL)
		if err != nil {
			return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
		}
		query := u.Query()
		query.Set("page", strconv.Itoa(page))
		u.RawQuery = query.Encode()
		rawURL = u.String()
	}
	if count == 0 {
		proxySourceRecordOutcome(source.Name, true, now)
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: errors.New("no valid proxies in response")}
	}
	if err := writer.Flush(); err != nil {
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
	}
	if err := file.Close(); err != nil {
		return proxySourceOutcome{source: source, state: proxySourceStateFailed, err: err}
	}
	complete = true
	proxySourceRecordOutcome(source.Name, false, now)
	return proxySourceOutcome{source: source, state: proxySourceStateFresh, path: path}
}

// proxySourceTokenSeparators split the loose line formats public lists use:
// one entry per line, comma or semicolon separated values.
func proxySourceTokenSeparators(r rune) bool {
	return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\r'
}

// Total file size and endpoint count are unbounded; a single malformed line is
// bounded to 1 MiB and reported as a failure, never silently truncated.
func streamProxyList(ctx context.Context, reader io.Reader, scheme string, emit func(string) error) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := strings.TrimSpace(scanner.Text())
		// A captive portal or an HTML error page is not a proxy list.
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<") {
			continue
		}
		for _, token := range strings.FieldsFunc(line, proxySourceTokenSeparators) {
			if scheme != "" && !strings.Contains(token, "://") {
				token = scheme + "://" + token
			}
			normalized, ok := normalizeProxyURL(token)
			if !ok {
				continue
			}
			if err := emit(normalized); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func streamGeonodeProxySource(reader io.Reader, page int, emit func(string) error) (bool, error) {
	var payload struct {
		Total *int `json:"total"`
		Page  *int `json:"page"`
		Limit *int `json:"limit"`
		Data  []struct {
			IP        string   `json:"ip"`
			Port      any      `json:"port"`
			Protocols []string `json:"protocols"`
		} `json:"data"`
	}
	body, err := io.ReadAll(io.LimitReader(reader, proxySourceMetadataBytes+1))
	if err != nil {
		return false, err
	}
	if len(body) > proxySourceMetadataBytes {
		return false, errors.New("JSON proxy page exceeds metadata size limit")
	}
	if err := common.Unmarshal(body, &payload); err != nil {
		return false, err
	}
	if payload.Page != nil && *payload.Page != page {
		return false, errors.New("proxy API returned an unexpected page")
	}
	for _, item := range payload.Data {
		var port string
		switch value := item.Port.(type) {
		case string:
			port = value
		case float64:
			if value > 0 && value <= 65535 && value == float64(int(value)) {
				port = strconv.Itoa(int(value))
			}
		}
		if port == "" || item.IP == "" {
			continue
		}
		scheme := "http"
		for _, protocol := range item.Protocols {
			switch strings.ToLower(protocol) {
			case "socks4", "socks5", "socks5h", "http", "https":
				scheme = strings.ToLower(protocol)
				break
			}
			if scheme != "http" {
				break
			}
		}
		host := item.IP
		if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		normalized, ok := normalizeProxyURL(scheme + "://" + host + ":" + port)
		if !ok {
			continue
		}
		if err := emit(normalized); err != nil {
			return false, err
		}
	}
	if payload.Total == nil || payload.Limit == nil {
		return false, errors.New("proxy API omitted pagination metadata")
	}
	if *payload.Total < 0 || *payload.Limit <= 0 {
		return false, errors.New("proxy API returned invalid pagination metadata")
	}
	lastPage := (*payload.Total - 1) / *payload.Limit
	if len(payload.Data) == 0 && page <= lastPage {
		return false, errors.New("proxy API returned an empty page before its advertised total")
	}
	return page <= lastPage, nil
}

// normalizeProxyURL rewrites one list token into a proxy URL the relay can
// dial: bare ip:port, scheme://ip:port, ip:port:user:pass and bracketed IPv6
// are accepted, everything else is dropped.
func normalizeProxyURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	scheme := "http"
	if idx := strings.Index(raw, "://"); idx >= 0 {
		scheme = strings.ToLower(raw[:idx])
		raw = raw[idx+3:]
	}
	if idx := strings.IndexAny(raw, "/?#"); idx >= 0 {
		raw = raw[:idx]
	}
	switch scheme {
	case "http", "https", "socks4", "socks5", "socks5h":
	default:
		return "", false
	}
	if !strings.Contains(raw, "@") && strings.Count(raw, ":") == 3 {
		parts := strings.Split(raw, ":")
		if parts[0] != "" && parts[1] != "" {
			raw = parts[2] + ":" + parts[3] + "@" + parts[0] + ":" + parts[1]
		}
	}
	userinfo := ""
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		userinfo = raw[:at+1]
		raw = raw[at+1:]
	}
	host, port := "", ""
	if strings.HasPrefix(raw, "[") {
		end := strings.Index(raw, "]")
		if end < 0 || !strings.HasPrefix(raw[end+1:], ":") {
			return "", false
		}
		host, port = raw[:end+1], raw[end+2:]
	} else {
		parts := strings.Split(raw, ":")
		if len(parts) != 2 {
			return "", false
		}
		host, port = parts[0], parts[1]
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 || strings.TrimSpace(host) == "" {
		return "", false
	}
	return scheme + "://" + userinfo + host + ":" + strconv.Itoa(number), true
}

var proxySourceRefreshRunning atomic.Bool

var proxySourceLastResult = struct {
	sync.Mutex
	hasRun bool
	result ProxySourceRefreshResult
}{}

// LastProxySourceRefresh returns the most recent sweep summary.
func LastProxySourceRefresh() (ProxySourceRefreshResult, bool) {
	proxySourceLastResult.Lock()
	defer proxySourceLastResult.Unlock()
	return proxySourceLastResult.result, proxySourceLastResult.hasRun
}

// RefreshProxySources fetches every configured source with bounded
// concurrency, applies the freshness gate, deduplicates across sources and
// inserts the new proxies in batches.
func RefreshProxySources(ctx context.Context) ProxySourceRefreshResult {
	if !proxySourceRefreshRunning.CompareAndSwap(false, true) {
		now := time.Now().Unix()
		return ProxySourceRefreshResult{
			Skipped:    true,
			Errors:     []string{"another proxy source refresh is already running"},
			StartedAt:  now,
			FinishedAt: now,
		}
	}
	defer proxySourceRefreshRunning.Store(false)

	started := time.Now()
	sweep := strconv.FormatInt(started.UnixNano(), 36) + "-" + common.GetRandomString(16)
	result := ProxySourceRefreshResult{StartedAt: started.Unix()}
	sources := proxySourceInventory()
	result.Sources = len(sources)

	outcomes := make([]proxySourceOutcome, len(sources))
	defer func() {
		for _, outcome := range outcomes {
			if outcome.path != "" {
				_ = os.Remove(outcome.path)
			}
		}
	}()
	semaphore := make(chan struct{}, proxySourceMaxConcurrency)
	var aborted atomic.Bool
	var wg sync.WaitGroup
	for index := range sources {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				outcomes[offset] = proxySourceOutcome{source: sources[offset], state: proxySourceStateFailed, err: ctx.Err()}
				return
			}
			if aborted.Load() {
				outcomes[offset] = proxySourceOutcome{source: sources[offset], state: proxySourceStateAborted}
				return
			}
			outcomes[offset] = loadProxySource(ctx, sources[offset], started, &aborted)
		}(index)
	}
	wg.Wait()

	queued := make([]model.ProxyPoolProxy, 0, proxySourceBatchSize)
	flush := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidates, added, err := model.ImportProxySourceBatch(ctx, sweep, queued)
		if err != nil {
			return err
		}
		result.Candidates += candidates
		result.Added += added
		queued = queued[:0]
		return nil
	}
	freshSources := make([]string, 0, len(sources))
	for index := range outcomes {
		outcome := &outcomes[index]
		switch outcome.state {
		case proxySourceStateFresh:
			result.Fresh++
			freshSources = append(freshSources, outcome.source.Name)
		case proxySourceStateStale:
			result.Stale++
		case proxySourceStateCooledDown:
			result.CooledDown++
		case proxySourceStateAborted:
			result.Failed++
			result.Errors = append(result.Errors, outcome.source.Name+": aborted after a rate limit")
		case proxySourceStateFailed:
			result.Failed++
			result.Errors = append(result.Errors, outcome.source.Name+": "+outcome.err.Error())
			common.SysError("proxy source " + outcome.source.Name + " failed: " + outcome.err.Error())
		}
		if outcome.path == "" {
			continue
		}
		file, err := os.Open(outcome.path)
		if err != nil {
			result.Errors = append(result.Errors, "inventory spool open failed: "+err.Error())
			break
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			queued = append(queued, model.ProxyPoolProxy{
				Name:          outcome.source.Name,
				SourceName:    outcome.source.Name,
				URL:           scanner.Text(),
				ProxyType:     "standard",
				ProxyProtocol: outcome.source.Protocol,
				Enabled:       true,
			})
			if len(queued) == proxySourceBatchSize {
				if err = flush(); err != nil {
					break
				}
			}
		}
		if err == nil {
			err = scanner.Err()
		}
		_ = file.Close()
		if err == nil {
			err = flush()
		}
		if err != nil {
			result.Errors = append(result.Errors, "inventory insert failed: "+err.Error())
			common.SysError("proxy source inventory insert failed: " + err.Error())
			break
		}
	}

	if ctx.Err() == nil && len(freshSources) > 0 {
		removed, pruneErr := model.PruneProxySourceSweep(sweep, freshSources)
		if pruneErr != nil {
			result.Errors = append(result.Errors, "inventory prune failed: "+pruneErr.Error())
			common.SysError("proxy source inventory prune failed: " + pruneErr.Error())
		} else {
			result.Removed = removed
		}
	}

	result.FinishedAt = time.Now().Unix()
	model.RecordProxyPoolEvent(0, -1, 0, "", "source_refresh", fmt.Sprintf(
		"Public proxy refresh: %d sources, %d fresh, %d stale, %d failed, %d cooled down, %d candidates, %d new, %d removed",
		result.Sources, result.Fresh, result.Stale, result.Failed, result.CooledDown, result.Candidates, result.Added, result.Removed))

	proxySourceLastResult.Lock()
	proxySourceLastResult.result, proxySourceLastResult.hasRun = result, true
	proxySourceLastResult.Unlock()
	return result
}

// ProxySourceRefreshEnabled reports whether the hourly sweep runs.
func ProxySourceRefreshEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["ProxySourceRefreshEnabled"] == "true"
}

func refreshProxySourceCycle(ctx context.Context) {
	if !ProxySourceRefreshEnabled() {
		return
	}
	result := RefreshProxySources(ctx)
	if len(result.Errors) > 0 {
		summary := strings.Join(result.Errors, "; ")
		if len(summary) > 500 {
			summary = summary[:500]
		}
		common.SysError("proxy source refresh incomplete: " + summary)
	}
}

// proxySourceTicks emits one tick after the initial delay and then one tick
// per refresh interval.
func proxySourceTicks(ctx context.Context) <-chan time.Time {
	ticks := make(chan time.Time)
	go func() {
		defer close(ticks)
		initial := time.NewTimer(proxySourceInitialDelay)
		interval := time.NewTicker(proxySourceRefreshInterval)
		defer initial.Stop()
		defer interval.Stop()
		for {
			var tick time.Time
			select {
			case <-ctx.Done():
				return
			case tick = <-initial.C:
			case tick = <-interval.C:
			}
			select {
			case ticks <- tick:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ticks
}

// runProxySourceRefreshLoop consumes ticks until the context ends. The tick
// channel is injected so the schedule can be exercised without real timers.
func runProxySourceRefreshLoop(ctx context.Context, ticks <-chan time.Time, refresh func(context.Context)) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
			refresh(ctx)
		}
	}
}

// StartProxySourceRefresh runs the hourly inventory sweep for the process
// lifetime.
func StartProxySourceRefresh() {
	ctx := context.Background()
	ticks := proxySourceTicks(ctx)
	go runProxySourceRefreshLoop(ctx, ticks, refreshProxySourceCycle)
}
