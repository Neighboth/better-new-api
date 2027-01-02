package operation_setting

import (
	"fmt"
	"net/netip"
	"strings"
)

// ParseSandboxIPPool keeps routed blocks compact; an IPv6 /48 is one prefix.
// Assigning or routing the block remains the server administrator's job.
func ParseSandboxIPPool(raw string) ([]netip.Prefix, error) {
	if len(raw) > 16384 {
		return nil, fmt.Errorf("sandbox IP pool is too large")
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' })
	if len(fields) > 128 {
		return nil, fmt.Errorf("sandbox IP pool allows at most 128 addresses or prefixes")
	}
	var result []netip.Prefix
	for _, field := range fields {
		prefix, err := netip.ParsePrefix(field)
		if err != nil {
			address, addrErr := netip.ParseAddr(field)
			if addrErr != nil {
				return nil, fmt.Errorf("invalid sandbox source IP or prefix: %s", field)
			}
			address = address.Unmap()
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		address := prefix.Addr()
		if address.Is4In6() || address.Zone() != "" || !address.IsGlobalUnicast() || address.IsPrivate() || prefix.Bits() == 0 || (address.Is4() && prefix.Bits() < 8) || (address.Is6() && prefix.Bits() < 16) {
			return nil, fmt.Errorf("sandbox source pool requires public assigned addresses or routed prefixes")
		}
		prefix = prefix.Masked()
		for _, existing := range result {
			if prefix.Overlaps(existing) {
				return nil, fmt.Errorf("sandbox source IP prefixes must not overlap")
			}
		}
		result = append(result, prefix)
	}
	return result, nil
}
