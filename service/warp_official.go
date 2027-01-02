package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"time"
)

type officialWarpClient struct {
	address netip.AddrPort
	onReady func()
}

func newOfficialWarpClient(onReady func()) (warpRuntimeClient, error) {
	endpoint := os.Getenv("WARP_MASQUE_PROXY_URL")
	if endpoint == "" {
		endpoint = "socks5://127.0.0.1:40000"
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "socks5" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" {
		return nil, errors.New("invalid WARP MASQUE SOCKS endpoint")
	}
	address, err := netip.ParseAddrPort(parsed.Host)
	if err != nil || !address.Addr().IsLoopback() || address.Port() == 0 {
		return nil, errors.New("WARP MASQUE proxy must listen on a loopback address")
	}
	return &officialWarpClient{address: address, onReady: onReady}, nil
}

func (c *officialWarpClient) SOCKSAddr() netip.AddrPort { return c.address }
func (c *officialWarpClient) Stop() error               { return nil }
func (c *officialWarpClient) Rotate(context.Context) (netip.Addr, netip.Addr, error) {
	return netip.Addr{}, netip.Addr{}, errors.New("the official MASQUE client shares its verified exit; per-channel IP rotation is unavailable")
}

func (c *officialWarpClient) Start(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	ready := false
	for {
		conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", c.address.String())
		if err != nil {
			return fmt.Errorf("official WARP MASQUE sidecar is unavailable: %w", err)
		}
		_ = conn.Close()
		if !ready {
			ready = true
			if c.onReady != nil {
				c.onReady()
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
