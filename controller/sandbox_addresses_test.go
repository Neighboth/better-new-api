package controller

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSandboxPolicySourcePrefixesAcceptsIPRouteMaskFormats(t *testing.T) {
	for _, data := range []string{
		`[{"src":"2a01:d0:b67a::","srclen":48,"table":"100"}]`,
		`[{"src":"2a01:d0:b67a::/48","table":"netassist"}]`,
	} {
		assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("2a01:d0:b67a::/48")}, sandboxPolicySourcePrefixes([]byte(data)))
	}
}

func TestSandboxPolicySourcePrefixesExcludesDefaultsPrivateAndSingleAddresses(t *testing.T) {
	data := `[{"src":"all"},{"src":"::","srclen":0},{"src":"fd00::","srclen":48},{"src":"2a01:d0:b67a::1"},{"src":"2a01:d0:b67a::1","srclen":128},{"src":"2a01:d0:b67a::","srclen":129}]`
	assert.Empty(t, sandboxPolicySourcePrefixes([]byte(data)))
	assert.Nil(t, sandboxPolicySourcePrefixes([]byte(`invalid`)))
}
