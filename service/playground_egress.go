package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// One policy is shared by HTTP, HTTPS CONNECT and the sandbox webpage reader.
// It never inherits environment proxies, private-IP exceptions or insecure TLS.
type sandboxEgressDialer struct {
	resolver ssrfResolver
	dial     func(context.Context, string, string) (net.Conn, error)
	sites    []string
}

func newSandboxEgressDialer() *sandboxEgressDialer {
	d := &sandboxEgressDialer{resolver: net.DefaultResolver, dial: (&net.Dialer{Timeout: 8 * time.Second}).DialContext}
	// Public application pages use the same public-IP policy as any other site.
	// Do not deny its CDN addresses: they are shared by unrelated websites.
	// Operators can explicitly deny public hosts and aliases when needed.
	for _, host := range strings.Split(os.Getenv("PLAYGROUND_SANDBOX_DENY_HOSTS"), ",") {
		if host = strings.TrimSpace(host); host != "" {
			d.sites = append(d.sites, host)
		}
	}
	return d
}

func (d *sandboxEgressDialer) validateTarget(host string, port int) error {
	if port != 80 && port != 443 {
		return errors.New("sandbox network port is not allowed; use 80 or 443")
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || strings.ContainsAny(host, "@%/\\\x00") || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errors.New("sandbox network destination is not public")
	}
	for _, site := range d.sites {
		if strings.EqualFold(strings.TrimSuffix(site, "."), host) {
			return errors.New("sandbox access to the application site is not allowed")
		}
	}
	policy, _, err := webpageRenderProtection()
	if err != nil {
		return err
	}
	return policy.ValidateNetworkTarget(host, port)
}

func (d *sandboxEgressDialer) validateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 8192 || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("only public HTTP(S) URLs without credentials are permitted in sandbox")
	}
	if u.User != nil {
		return nil, errors.New("sandbox URL credentials are not permitted")
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return nil, errors.New("invalid sandbox network port")
		}
	}
	if err := d.validateTarget(u.Hostname(), port); err != nil {
		return nil, err
	}
	return u, nil
}

func (d *sandboxEgressDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("invalid sandbox network destination")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, errors.New("invalid sandbox network port")
	}
	if err := d.validateTarget(host, port); err != nil {
		return nil, err
	}
	addresses, err := d.resolver.LookupIPAddr(ctx, host)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("sandbox destination could not be resolved")
	}
	// Refuse the entire answer if any address is unsafe, and dial an inspected
	// literal only. DNS is never consulted again by the socket implementation.
	public := &common.SSRFProtection{AllowedPorts: []int{80, 443}, ApplyIPFilterForDomain: true}
	for _, address := range addresses {
		if address.Zone != "" || !public.IsIPAccessAllowed(address.IP) {
			return nil, errors.New("sandbox destination resolved to a private or reserved IP")
		}
	}
	var denied []net.IP
	for _, site := range d.sites {
		ips, err := d.resolver.LookupIPAddr(ctx, site)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("sandbox application-site address check is unavailable")
		}
		for _, ip := range ips {
			denied = append(denied, ip.IP)
		}
	}
	interfaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil, errors.New("sandbox local-address check is unavailable")
	}
	for _, address := range interfaces {
		if ip, ok := address.(*net.IPNet); ok {
			denied = append(denied, ip.IP)
		}
	}
	policy, _, err := webpageRenderProtection()
	if err != nil {
		return nil, err
	}
	for _, candidate := range addresses {
		if err := policy.ValidateResolvedIP(host, candidate.IP); err != nil {
			return nil, err
		}
		for _, ip := range denied {
			if candidate.IP.Equal(ip) {
				return nil, errors.New("sandbox access to the application or host IP is not allowed")
			}
		}
	}
	if network == "tcp" {
		// Try IPv4 first so unreachable IPv6 does not exhaust a short request deadline.
		sort.SliceStable(addresses, func(i, j int) bool {
			return addresses[i].IP.To4() != nil && addresses[j].IP.To4() == nil
		})
	}
	var lastErr error
	for _, candidate := range addresses {
		if !networkAllowsIP(network, candidate.IP) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Leave time for another validated address when one family has a route
		// but cannot connect, as with unavailable IPv6 on dual-stack hosts.
		attemptCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		conn, err := d.dial(attemptCtx, network, net.JoinHostPort(candidate.IP.String(), portText))
		cancel()
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("sandbox destination has no usable public address")
	}
	return nil, lastErr
}

type sandboxEgressTransport struct {
	*http.Transport
	dialer *sandboxEgressDialer
}

func (t *sandboxEgressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Validate every request, not only new sockets: keep-alive reuse must not
	// bypass hostname/credential checks or a changed application-site policy.
	if _, err := t.dialer.validateURL(req.URL.String()); err != nil {
		return nil, err
	}
	return t.Transport.RoundTrip(req)
}

func newSandboxHTTPClient(ctx context.Context, d *sandboxEgressDialer) *http.Client {
	return &http.Client{
		Transport: &sandboxEgressTransport{dialer: d, Transport: &http.Transport{DialContext: func(dialCtx context.Context, network, address string) (net.Conn, error) {
			conn, err := d.DialContext(dialCtx, network, address)
			if err != nil {
				return nil, err
			}
			return limitSandboxConn(ctx, conn), nil
		}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 8 * time.Second, MaxResponseHeaderBytes: 32 << 10, MaxIdleConns: 4, MaxIdleConnsPerHost: 2, IdleConnTimeout: 10 * time.Second}},
		Timeout: sandboxHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("sandbox redirect limit exceeded")
			}
			_, err := d.validateURL(req.URL.String())
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return err
		},
	}
}
