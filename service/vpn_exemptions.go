package service

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var vpnFeedSources = []struct {
	repository string
	paths      []string
}{
	{"Joe12387/open-source-vpn-ip-lists", []string{"airvpn.txt", "ivpn.txt", "mullvad.txt", "nordvpn.txt", "ovpn.txt", "pia.txt", "protonvpn.txt", "riseupvpn.txt", "surfshark.txt", "windscribe.txt"}},
	{"NazgulCoder/IPLists", []string{"output/vpn-ipv4.txt", "output/vpn-ipv6.txt", "resources/cloudflare-warp.txt"}},
	{"X4BNet/lists_vpn", []string{"output/vpn/ipv4.txt", "output/vpn/ipv6.txt"}},
	{"josephrocca/is-vpn", []string{"vpn-or-datacenter-ipv4-ranges.txt", "vpn-or-datacenter-ipv6-ranges.txt"}},
}

// ParseVPNPrefixes accepts IPv4, IPv6 and CIDR without expanding any block.
func ParseVPNPrefixes(body io.Reader) ([]netip.Prefix, error) {
	limited := &io.LimitedReader{R: body, N: 16*1024*1024 + 1}
	scanner := bufio.NewScanner(limited)
	var result []netip.Prefix
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
		if line == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(line)
		if err != nil {
			address, addrErr := netip.ParseAddr(line)
			if addrErr != nil {
				continue
			}
			address = address.Unmap()
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		if prefix.Bits() > 0 {
			result = append(result, prefix.Masked())
		}
	}
	if limited.N <= 0 {
		return nil, fmt.Errorf("VPN feed exceeds size limit")
	}
	return result, scanner.Err()
}

func StartVPNExemptionRefresh() {
	cacheDir := os.Getenv("LOG_DIR")
	if cacheDir == "" {
		cacheDir = "./logs"
	}
	cacheFile := filepath.Join(cacheDir, "vpn-exemptions.txt")
	if file, err := os.Open(cacheFile); err == nil {
		if prefixes, parseErr := ParseVPNPrefixes(file); parseErr == nil {
			model.SetVPNExemptPrefixes(prefixes)
		}
		file.Close()
	}
	client := &http.Client{Timeout: 30 * time.Second}
	lastGood := map[string][]netip.Prefix{}
	sourceCount := 0
	for _, source := range vpnFeedSources {
		sourceCount += len(source.paths)
	}
	for {
		for _, source := range vpnFeedSources {
			for _, path := range source.paths {
				url := "https://raw.githubusercontent.com/" + source.repository + "/HEAD/" + path
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				request, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
				request.Header.Set("User-Agent", "new-api VPN exemption feed updater")
				response, err := client.Do(request)
				if err == nil {
					if response.StatusCode == http.StatusOK {
						prefixes, parseErr := ParseVPNPrefixes(response.Body)
						if parseErr == nil && len(prefixes) > 0 {
							lastGood[url] = prefixes
						} else {
							err = fmt.Errorf("invalid or empty feed: %v", parseErr)
						}
					} else {
						err = fmt.Errorf("HTTP %d", response.StatusCode)
					}
					response.Body.Close()
				}
				cancel()
				if err != nil {
					common.SysError(fmt.Sprintf("VPN exemption feed %s: %v", url, err))
				}
			}
		}
		var combined []netip.Prefix
		for _, prefixes := range lastGood {
			combined = append(combined, prefixes...)
		}
		if len(combined) > 0 {
			// Keep the persisted startup snapshot on partial fetch failures too.
			if old, err := os.Open(cacheFile); err == nil {
				prefixes, _ := ParseVPNPrefixes(old)
				old.Close()
				if len(lastGood) < sourceCount {
					combined = append(combined, prefixes...)
				}
			}
			model.SetVPNExemptPrefixes(combined)
			unique := map[netip.Prefix]bool{}
			var output strings.Builder
			for _, prefix := range combined {
				if !unique[prefix] {
					unique[prefix] = true
					output.WriteString(prefix.String() + "\n")
				}
			}
			if err := os.MkdirAll(cacheDir, 0700); err == nil {
				if err := os.WriteFile(cacheFile+".tmp", []byte(output.String()), 0600); err == nil {
					_ = os.Rename(cacheFile+".tmp", cacheFile)
				}
			}
			common.SysLog(fmt.Sprintf("VPN exemption feeds refreshed: %d prefixes", len(unique)))
		}
		time.Sleep(24 * time.Hour)
	}
}
