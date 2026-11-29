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
