package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

var activeModelRequests = struct {
	sync.Mutex
	counts map[string]int
}{counts: map[string]int{}}

// GetUserConcurrencyStatus reads the same active leases used by enforcement.
func GetUserConcurrencyStatus(ctx context.Context, userID int, group string) (map[string]any, error) {
	key := fmt.Sprintf("model-concurrency:%d:%s", userID, group)
	limit := setting.GetGroupConcurrencyLimit(group)
	used := 0
	if common.RedisEnabled {
		if common.RDB == nil {
			return nil, errors.New("Redis unavailable")
		}
		result, err := redis.NewScript(`local t = redis.call('TIME'); local now = t[1]*1000 + math.floor(t[2]/1000); return redis.call('ZCOUNT', KEYS[1], '(' .. now, '+inf')`).Run(ctx, common.RDB, []string{key}).Int()
		if err != nil {
			return nil, err
		}
		used = result
	} else {
		activeModelRequests.Lock()
		used = activeModelRequests.counts[key]
		activeModelRequests.Unlock()
	}
	return map[string]any{"group": group, "limit": limit, "used": used, "remaining": max(0, limit-used)}, nil
}

var acquireModelLease = redis.NewScript(`
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[1]) then return 0 end
redis.call('ZADD', KEYS[1], now + 120000, ARGV[2])
redis.call('PEXPIRE', KEYS[1], 120000)
return 1
`)

var renewModelLease = redis.NewScript(`
local expires = redis.call('ZSCORE', KEYS[1], ARGV[1])
if not expires then return 0 end
local t = redis.call('TIME')
local now = t[1] * 1000 + math.floor(t[2] / 1000)
if tonumber(expires) <= now then
  redis.call('ZREM', KEYS[1], ARGV[1])
  return 0
end
redis.call('ZADD', KEYS[1], now + 120000, ARGV[1])
redis.call('PEXPIRE', KEYS[1], 120000)
return 1
`)

// ModelRequestConcurrencyLimit holds a slot until the complete handler,
// including a streamed response, returns. Redis leases recover crashed nodes;
// renewal keeps long streams counted and cancels a request if its lease is lost.
func ModelRequestConcurrencyLimit() gin.HandlerFunc {
	return modelRequestConcurrencyHandler(func(c *gin.Context) { c.Next() })
}

// modelRequestConcurrencyHandler also wraps dispatchers that can complete a
// relay directly instead of continuing the Gin handler chain.
func modelRequestConcurrencyHandler(next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service.CanResumeStream(c.GetHeader("Last-Event-ID"), c.GetInt("id")) {
			next(c)
			return
		}
		// Resolve the authorized request group before dispatch, including hosted
		// relays that complete inside the distributor.
		// An auto group's selected backend can change on retries, and direct
		// hosted relays need a slot before any backend has been selected.
		group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
		}
		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		}
		if isPlaygroundPath(c.Request.URL.Path) {
			playgroundRequest := &dto.PlayGroundRequest{}
			if err := common.UnmarshalBodyReusable(c, playgroundRequest); err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidPlayground, map[string]any{"Error": err.Error()}))
				return
			}
			if playgroundRequest.Group != "" {
				if playgroundRequest.Group != group && !service.GroupInUserUsableGroups(group, playgroundRequest.Group) {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
					return
				}
				group = playgroundRequest.Group
				common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
			}
		}
		if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) || c.GetBool("anonymous_api_request") {
			next(c)
			return
		}
		limit := setting.GetGroupConcurrencyLimit(group)
		if limit <= 0 {
			next(c)
			return
		}
		ctx, cancel := context.WithCancel(c.Request.Context())
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		release, allowed, err := takeModelConcurrency(ctx, cancel, fmt.Sprintf("model-concurrency:%d:%s", c.GetInt("id"), group), limit)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "concurrency_limit_check_failed")
			return
		}
		if !allowed {
			c.Header("Retry-After", "1")
			abortWithRateLimitError(c, "MODEL_CONCURRENCY_LIMIT_EXCEEDED", "The concurrent request limit has been reached. Retry after an active request completes.", limit, 0)
			return
		}
		defer release()
		next(c)
	}
}

func takeModelConcurrency(ctx context.Context, cancel context.CancelFunc, key string, limit int) (func(), bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if !common.RedisEnabled {
		activeModelRequests.Lock()
		defer activeModelRequests.Unlock()
		if activeModelRequests.counts[key] >= limit {
			return nil, false, nil
		}
		activeModelRequests.counts[key]++
		return func() {
			activeModelRequests.Lock()
			defer activeModelRequests.Unlock()
			activeModelRequests.counts[key]--
			if activeModelRequests.counts[key] == 0 {
				delete(activeModelRequests.counts, key)
			}
		}, true, nil
	}
	if common.RDB == nil {
		return nil, false, errors.New("Redis unavailable")
	}
	rdb := common.RDB
	id := common.GetUUID()
	checkCtx, checkCancel := context.WithTimeout(ctx, 3*time.Second)
	allowed, err := acquireModelLease.Run(checkCtx, rdb, []string{key}, limit, id).Int()
	checkCancel()
	if err != nil || allowed == 0 {
		return nil, false, err
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				renewCtx, renewCancel := context.WithTimeout(ctx, 3*time.Second)
				ok, err := renewModelLease.Run(renewCtx, rdb, []string{key}, id).Int()
				renewCancel()
				if err != nil || ok != 1 {
					cancel()
					return
				}
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer releaseCancel()
		if err := rdb.ZRem(releaseCtx, key, id).Err(); err != nil {
			common.SysError("release model concurrency lease: " + err.Error())
		}
	}, true, nil
}
