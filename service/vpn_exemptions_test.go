package service

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestVPNFeedParsesMixedAddressesAndMasksPrefixes(t *testing.T) {
	prefixes, err := ParseVPNPrefixes(strings.NewReader("# list\n192.0.2.1\n198.51.100.7/24 # vpn\n2001:db8:1234::1/48\ninvalid\n0.0.0.0/0\n"))
	require.NoError(t, err)
	require.Len(t, prefixes, 3)
	assert.Equal(t, "192.0.2.1/32", prefixes[0].String())
	assert.Equal(t, "198.51.100.0/24", prefixes[1].String())
	assert.Equal(t, "2001:db8:1234::/48", prefixes[2].String())
}
