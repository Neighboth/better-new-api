package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
)

const (
	onlinePresenceTTLSeconds = int64(45)
	onlinePresenceRedisKey   = "site:online_presence"
)

var (
	onlinePresenceMu    sync.Mutex
	onlinePresenceStore = make(map[string]int64)
)

// RecordOnlinePresence records an active heartbeat for a unique identity
// ("user:<id>" for authenticated accounts or "guest:<visitor_id>" for visitors).
// Multiple open tabs for the same account or browser visitor share the same key
// and are counted once.
func RecordOnlinePresence(identityKey string) {
	key := strings.TrimSpace(identityKey)
	if key == "" {
		return
	}
	now := time.Now().Unix()

	onlinePresenceMu.Lock()
	onlinePresenceStore[key] = now
	// Opportunistic prune when map grows
	if len(onlinePresenceStore) > 256 {
		cutoff := now - onlinePresenceTTLSeconds
		for k, ts := range onlinePresenceStore {
			if ts < cutoff {
				delete(onlinePresenceStore, k)
			}
		}
	}
	onlinePresenceMu.Unlock()

	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = common.RDB.ZAdd(ctx, onlinePresenceRedisKey, &redis.Z{
			Score:  float64(now),
			Member: key,
		}).Err()
		_ = common.RDB.Expire(ctx, onlinePresenceRedisKey, 3*time.Minute).Err()
	}
}

// CountActiveOnlineUsers returns the exact number of unique online accounts and
// visitors whose heartbeat occurred within the active TTL window.
func CountActiveOnlineUsers() int64 {
	now := time.Now().Unix()
	cutoff := now - onlinePresenceTTLSeconds

	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = common.RDB.ZRemRangeByScore(ctx, onlinePresenceRedisKey, "-inf", fmt.Sprintf("(%d", cutoff)).Err()
		if cnt, err := common.RDB.ZCard(ctx, onlinePresenceRedisKey).Result(); err == nil {
			return cnt
		}
	}

	onlinePresenceMu.Lock()
	defer onlinePresenceMu.Unlock()
	for k, ts := range onlinePresenceStore {
		if ts < cutoff {
			delete(onlinePresenceStore, k)
		}
	}
	return int64(len(onlinePresenceStore))
}

type ActiveOnlineEntry struct {
	Key        string
	UserID     int
	IsGuest    bool
	LastSeenAt int64
}

// ListActiveOnlineIdentities returns every currently active online identity
// (authenticated users + guest visitors) sorted by most recent heartbeat.
func ListActiveOnlineIdentities() []ActiveOnlineEntry {
	now := time.Now().Unix()
	cutoff := now - onlinePresenceTTLSeconds
	entries := make([]ActiveOnlineEntry, 0)

	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = common.RDB.ZRemRangeByScore(ctx, onlinePresenceRedisKey, "-inf", fmt.Sprintf("(%d", cutoff)).Err()
		if zs, err := common.RDB.ZRevRangeWithScores(ctx, onlinePresenceRedisKey, 0, -1).Result(); err == nil {
			for _, z := range zs {
				key, _ := z.Member.(string)
				entries = append(entries, parseOnlineIdentityKey(key, int64(z.Score)))
			}
			return entries
		}
	}

	onlinePresenceMu.Lock()
	for k, ts := range onlinePresenceStore {
		if ts < cutoff {
			delete(onlinePresenceStore, k)
			continue
		}
		entries = append(entries, parseOnlineIdentityKey(k, ts))
	}
	onlinePresenceMu.Unlock()

	// Sort newest heartbeat first
	for i := 0; i < len(entries); i++ {
		for j := i + 1; j < len(entries); j++ {
			if entries[j].LastSeenAt > entries[i].LastSeenAt {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
	}
	return entries
}

func parseOnlineIdentityKey(key string, ts int64) ActiveOnlineEntry {
	entry := ActiveOnlineEntry{Key: key, LastSeenAt: ts}
	if strings.HasPrefix(key, "user:") {
		rawID := strings.TrimPrefix(key, "user:")
		var uid int
		_, _ = fmt.Sscanf(rawID, "%d", &uid)
		entry.UserID = uid
		entry.IsGuest = uid <= 0
	} else {
		entry.IsGuest = true
	}
	return entry
}
