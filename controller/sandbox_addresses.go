package controller

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os/exec"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// GetSandboxSourceAddresses lists addresses and routed prefixes, never expands
// a subnet into individual IPs. Access is restricted to settings administrators.
func GetSandboxSourceAddresses(c *gin.Context) {
	type address struct {
		Value     string `json:"value"`
		Interface string `json:"interface"`
		Kind      string `json:"kind"`
	}
	entries := make(map[string]address)
	interfaces, err := net.Interfaces()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Server addresses are unavailable"})
		return
	}
	for _, iface := range interfaces {
		addrs, _ := iface.Addrs()
		for _, item := range addrs {
			prefix, err := netip.ParsePrefix(item.String())
			if err != nil || !prefix.Addr().IsGlobalUnicast() || prefix.Addr().IsPrivate() {
				continue
			}
			value := prefix.Addr().String()
			entries[value] = address{Value: value, Interface: iface.Name, Kind: "address"}
		}
	}
	// Linux routing tables can contain a routed /48 without assigning every
	// address to an interface. Read the compact route records with a deadline.
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	for _, family := range []string{"-4", "-6"} {
		data, err := exec.CommandContext(ctx, "ip", "-j", family, "route", "show", "table", "all").Output()
		if err != nil || len(data) > 4<<20 {
			continue
		}
		var routes []struct {
			Dst  string `json:"dst"`
			Dev  string `json:"dev"`
			Type string `json:"type"`
		}
		if common.Unmarshal(data, &routes) != nil {
			continue
		}
		for _, route := range routes {
			prefix, err := netip.ParsePrefix(route.Dst)
			// A connected public subnet includes neighbours' addresses. Only an
			// explicitly local prefix or a source policy declares a usable pool.
			if err != nil || prefix.Bits() == 0 || prefix.IsSingleIP() || !prefix.Addr().IsGlobalUnicast() || prefix.Addr().IsPrivate() || route.Type != "local" {
				continue
			}
			value := prefix.Masked().String()
			entries[value] = address{Value: value, Interface: route.Dev, Kind: "prefix"}
		}
		// Source-policy routing is commonly used for delegated IPv6 /48 pools;
		// it may exist without a connected /48 route on any interface.
		data, err = exec.CommandContext(ctx, "ip", "-j", family, "rule", "show").Output()
		if err != nil || len(data) > 4<<20 {
			continue
		}
		for _, prefix := range sandboxPolicySourcePrefixes(data) {
			value := prefix.Masked().String()
			if _, exists := entries[value]; !exists {
				entries[value] = address{Value: value, Kind: "prefix"}
			}
		}
	}
	values := make([]string, 0, len(entries))
	for value := range entries {
		values = append(values, value)
	}
	slices.Sort(values)
	page, _ := strconv.Atoi(c.DefaultQuery("p", "1"))
	size := 20
	page = min(max(page, 1), max(1, (len(values)+size-1)/size))
	start := min((page-1)*size, len(values))
	items := make([]address, 0, size)
	for _, value := range values[start:min(start+size, len(values))] {
		items = append(items, entries[value])
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "total": len(values), "page": page, "page_size": size}})
}

// iproute2 versions encode a rule's mask either inside src or in srclen.
func sandboxPolicySourcePrefixes(data []byte) []netip.Prefix {
	var rules []struct {
		Src    string `json:"src"`
		SrcLen *int   `json:"srclen"`
	}
	if common.Unmarshal(data, &rules) != nil {
		return nil
	}
	prefixes := make([]netip.Prefix, 0, len(rules))
	for _, rule := range rules {
		prefix, err := netip.ParsePrefix(rule.Src)
		if err != nil && rule.SrcLen != nil {
			address, addressErr := netip.ParseAddr(rule.Src)
			if addressErr == nil {
				prefix = netip.PrefixFrom(address, *rule.SrcLen)
			}
		}
		if !prefix.IsValid() || prefix.Bits() == 0 || prefix.IsSingleIP() || !prefix.Addr().IsGlobalUnicast() || prefix.Addr().IsPrivate() {
			continue
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes
}
