package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"sync"

	"github.com/QuantumNous/new-api/setting/operation_setting"
)

type sandboxSourceIPKey struct{}
type sandboxSourceIPs struct{ addresses []netip.Addr }

var sandboxSourceLeases = struct {
	sync.Mutex
	used map[netip.Addr]int
}{used: map[netip.Addr]int{}}

// Addresses are allocated only for active executions. Large prefixes are never
// expanded, and exhausted pools share the least-used address instead of failing.
func withSandboxSourceIPs(ctx context.Context, userID int, setting *operation_setting.PlaygroundSetting) (context.Context, func(), error) {
	if setting.CodeExecUseServerIP {
		return ctx, func() {}, nil
	}
	prefixes, err := operation_setting.ParseSandboxIPPool(setting.CodeExecSourceIPPool)
	if err != nil || len(prefixes) == 0 {
		return ctx, nil, fmt.Errorf("%w: configure assigned sandbox source IPs", ErrSandboxResourceLimitInvalid)
	}
	sandboxSourceLeases.Lock()
	var chosen []netip.Addr
	for _, ipv4 := range []bool{true, false} {
		var best netip.Addr
		bestUse := int(^uint(0) >> 1)
		for _, prefix := range prefixes {
			if prefix.Addr().Is4() != ipv4 {
				continue
			}
			bits := prefix.Addr().BitLen() - prefix.Bits()
			size := new(big.Int).Lsh(big.NewInt(1), uint(bits))
			first := new(big.Int).SetBytes(prefix.Addr().AsSlice())
			if ipv4 && bits >= 2 {
				// CIDR network/broadcast addresses are not usable source hosts.
				first.Add(first, big.NewInt(1))
				size.Sub(size, big.NewInt(2))
			}
			digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", userID, prefix)))
			offset := new(big.Int).Mod(new(big.Int).SetBytes(digest[:]), size)
			for attempt := 0; attempt <= len(sandboxSourceLeases.used); attempt++ {
				value := new(big.Int).Add(first, offset)
				bytes := value.FillBytes(make([]byte, prefix.Addr().BitLen()/8))
				address, _ := netip.AddrFromSlice(bytes)
				use := sandboxSourceLeases.used[address]
				if use < bestUse {
					best, bestUse = address, use
				}
				if use == 0 {
					break
				}
				offset.Add(offset, big.NewInt(1)).Mod(offset, size)
				if offset.Sign() == 0 && size.IsInt64() && int64(attempt+1) >= size.Int64() {
					break
				}
			}
			if bestUse == 0 {
				break
			}
		}
		if best.IsValid() {
			sandboxSourceLeases.used[best]++
			chosen = append(chosen, best)
		}
	}
	sandboxSourceLeases.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			sandboxSourceLeases.Lock()
			defer sandboxSourceLeases.Unlock()
			for _, address := range chosen {
				sandboxSourceLeases.used[address]--
				if sandboxSourceLeases.used[address] <= 0 {
					delete(sandboxSourceLeases.used, address)
				}
			}
		})
	}
	return context.WithValue(ctx, sandboxSourceIPKey{}, sandboxSourceIPs{addresses: chosen}), release, nil
}

func dialSandboxSource(ctx context.Context, network, address string) (net.Conn, error) {
	pool, configured := ctx.Value(sandboxSourceIPKey{}).(sandboxSourceIPs)
	if !configured {
		return (&net.Dialer{Timeout: sandboxHTTPTimeout}).DialContext(ctx, network, address)
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	target, err := netip.ParseAddr(host)
	if err != nil {
		return nil, err
	}
	for _, source := range pool.addresses {
		if source.Is4() != target.Is4() {
			continue
		}
		dialer := net.Dialer{Timeout: sandboxHTTPTimeout, LocalAddr: &net.TCPAddr{IP: net.IP(source.AsSlice())}, Control: sandboxSourceIPControl}
		return dialer.DialContext(ctx, network, address)
	}
	return nil, fmt.Errorf("sandbox source pool has no address for this IP family")
}
