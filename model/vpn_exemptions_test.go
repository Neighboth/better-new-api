package model

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/netip"
	"testing"
)

func TestVPNExemptionsCoverCIDRWithoutSuppressingBehavior(t *testing.T) {
	setupDeepRiskTestDB(t)
	SetVPNExemptPrefixes([]netip.Prefix{netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("2001:db8:1234::/48")})
	t.Cleanup(func() { SetVPNExemptPrefixes(nil) })
	assert.True(t, IsVPNExemptIP("198.51.100.250"))
	assert.True(t, IsVPNExemptIP("::ffff:198.51.100.1"))
	assert.True(t, IsVPNExemptIP("2001:db8:1234:ffff::1"))
	assert.False(t, IsVPNExemptIP("2001:db8:1235::1"))
	assert.False(t, IsVPNExemptIP("garbage"))
	events := []SuspiciousEvent{{UserId: 1, IP: "198.51.100.1", EventType: SuspiciousEventMultiAccountIP, Status: SuspiciousStatusOpen}, {UserId: 1, IP: "198.51.100.1", EventType: "repeated_model_request", Status: SuspiciousStatusOpen}, {UserId: 2, IP: "192.0.2.1", EventType: "asn_risk", Status: SuspiciousStatusOpen}}
	require.NoError(t, DB.Create(&events).Error)
	items, total, summary, err := ListSuspiciousEvents(SuspiciousEventFilter{})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, "repeated_model_request", items[0].EventType)
	assert.EqualValues(t, 1, summary.OpenCount)
}
func TestRepeatedModelRequestsRetainRealEvidenceWithoutPromptText(t *testing.T) {
	setupDeepRiskTestDB(t)
	repeatedRequests.Lock()
	repeatedRequests.windows = map[string]repeatedRequestWindow{}
	repeatedRequests.Unlock()
	t.Cleanup(func() {
		repeatedRequests.Lock()
		repeatedRequests.windows = map[string]repeatedRequestWindow{}
		repeatedRequests.Unlock()
	})
	for range 19 {
		RecordRepeatedModelRequest(7, "review", "192.0.2.7", []byte(`{"model":"test-model","messages":[{"role":"user","content":"private message"}]}`))
	}
	var count int64
	require.NoError(t, DB.Model(&SuspiciousEvent{}).Count(&count).Error)
	assert.Zero(t, count)
	RecordRepeatedModelRequest(7, "review", "192.0.2.7", []byte(`{"messages":[{"role":"user","content":"private message"}],"model":"test-model"}`))
	var event SuspiciousEvent
	require.NoError(t, DB.First(&event).Error)
	assert.Equal(t, "repeated_model_request", event.EventType)
	assert.Contains(t, event.DetailsData, `"count":20`)
	assert.Contains(t, event.DetailsData, "request_sha256")
	assert.Contains(t, event.DetailsData, "observed_at")
	assert.NotContains(t, event.DetailsData, "private message")
}
