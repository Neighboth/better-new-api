package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSandboxIPPoolRejectsLocalAndOverlappingNetworks(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.0/8", "::1", "fe80::/64", "0.0.0.0/0", "::/0", "8.8.8.0/24\n8.8.8.8", "not-an-address"} {
		t.Run(raw, func(t *testing.T) {
			_, err := ParseSandboxIPPool(raw)
			require.Error(t, err)
		})
	}
	prefixes, err := ParseSandboxIPPool("2606:4700:1234::1/48, 8.8.8.8")
	require.NoError(t, err)
	require.Len(t, prefixes, 2)
	assert.Equal(t, "2606:4700:1234::/48", prefixes[0].String())
	assert.Equal(t, "8.8.8.8/32", prefixes[1].String())
}
