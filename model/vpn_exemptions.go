package model

import (
	"net/netip"
	"sort"
	"sync"
)

// VPN addresses exempt only network-sharing signals; payment, prompt and
// authentication evidence must remain visible independently.
var vpnExemptions = struct {
	sync.RWMutex
	prefixes map[netip.Prefix]struct{}
	bits     []int
}{}

func SetVPNExemptPrefixes(prefixes []netip.Prefix) {
	set := make(map[netip.Prefix]struct{}, len(prefixes))
	bits := map[int]bool{}
	for _, prefix := range prefixes {
		if !prefix.IsValid() || prefix.Bits() == 0 {
			continue
		}
		prefix = prefix.Masked()
		set[prefix] = struct{}{}
		bits[prefix.Bits()] = true
	}
	lengths := make([]int, 0, len(bits))
	for bit := range bits {
		lengths = append(lengths, bit)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(lengths)))
	vpnExemptions.Lock()
	vpnExemptions.prefixes, vpnExemptions.bits = set, lengths
	vpnExemptions.Unlock()
}

func IsVPNExemptIP(raw string) bool {
	address, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	address = address.Unmap()
	vpnExemptions.RLock()
	defer vpnExemptions.RUnlock()
	for _, bits := range vpnExemptions.bits {
		if bits > address.BitLen() {
			continue
		}
		if _, ok := vpnExemptions.prefixes[netip.PrefixFrom(address, bits).Masked()]; ok {
			return true
		}
	}
	return false
}

var ipOnlySuspicionTypes = []string{SuspiciousEventMultiAccountIP, SuspiciousEventBannedIPEvasion,
	SuspiciousEventRapidSignupIP, SuspiciousEventTokenIPSharing, SuspiciousEventRapidIPHopping}
