package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestOnlinePresenceTabDeduplicationAndExpiry(t *testing.T) {
	onlinePresenceMu.Lock()
	onlinePresenceStore = make(map[string]int64)
	onlinePresenceMu.Unlock()

	// Multiple tabs for the same logged-in user must count as 1
	RecordOnlinePresence("user:42")
	RecordOnlinePresence("user:42")
	RecordOnlinePresence("user:42")

	// Multiple tabs for the same guest browser must count as 1
	RecordOnlinePresence("guest:visitor-abc")
	RecordOnlinePresence("guest:visitor-abc")

	// Distinct user counts separately
	RecordOnlinePresence("user:99")

	// Guest visitors are tracked separately and must not inflate the
	// signed-in online account KPI that backs the online-user list.
	assert.Equal(t, int64(2), CountActiveOnlineUsers())

	// Simulate stale entry older than TTL
	onlinePresenceMu.Lock()
	onlinePresenceStore["guest:expired-visitor"] = time.Now().Unix() - onlinePresenceTTLSeconds - 5
	onlinePresenceMu.Unlock()

	assert.Equal(t, int64(2), CountActiveOnlineUsers(), "expired visitor must be pruned")
}
