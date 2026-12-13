package common

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func verificationStoreFixture(t *testing.T, useRedis bool) *miniredis.Miniredis {
	t.Helper()
	oldEnabled, oldClient, oldMap := RedisEnabled, RDB, verificationMap
	RedisEnabled, RDB, verificationMap = useRedis, nil, make(map[string]verificationValue)
	t.Cleanup(func() { RedisEnabled, RDB, verificationMap = oldEnabled, oldClient, oldMap })
	if !useRedis {
		return nil
	}
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	require.NoError(t, client.Ping(context.Background()).Err())
	RDB = client
	t.Cleanup(func() { _ = client.Close() })
	return server
}

func TestVerificationCodeCanBeConsumedOnlyOnceUnderConcurrency(t *testing.T) {
	for _, store := range []string{"memory", "redis"} {
		t.Run(store, func(t *testing.T) {
			verificationStoreFixture(t, store == "redis")
			require.NoError(t, RegisterVerificationCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
			results := make(chan bool, 2)
			var wg sync.WaitGroup
			for range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					results <- VerifyCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose)
				}()
			}
			wg.Wait()
			close(results)
			accepted := 0
			for result := range results {
				if result {
					accepted++
				}
			}
			assert.Equal(t, 1, accepted)
		})
	}
}

func TestVerificationCodeLocksAfterFiveWrongGuessesWithoutAffectingOtherPurpose(t *testing.T) {
	for _, store := range []string{"memory", "redis"} {
		t.Run(store, func(t *testing.T) {
			verificationStoreFixture(t, store == "redis")
			require.NoError(t, RegisterVerificationCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
			require.NoError(t, RegisterVerificationCodeWithKey("synthetic@example.com", "reset-token", PasswordResetPurpose))
			for range 5 {
				assert.False(t, VerifyCodeWithKey("synthetic@example.com", "wrong", EmailVerificationPurpose))
			}
			assert.False(t, VerifyCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
			assert.True(t, VerifyCodeWithKey("synthetic@example.com", "reset-token", PasswordResetPurpose))
		})
	}
}

func TestVerificationCodeRedisExpirationAndUnavailableStoreFailClosed(t *testing.T) {
	server := verificationStoreFixture(t, true)
	require.NoError(t, RegisterVerificationCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
	server.FastForward(time.Duration(VerificationValidMinutes) * time.Minute)
	assert.False(t, VerifyCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
	require.NoError(t, RegisterVerificationCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
	RDB = nil
	require.Error(t, RegisterVerificationCodeWithKey("other@example.com", "123abc", EmailVerificationPurpose))
	assert.False(t, VerifyCodeWithKey("synthetic@example.com", "123abc", EmailVerificationPurpose))
}
