package common

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type verificationValue struct {
	code     string
	time     time.Time
	attempts int
}

const (
	EmailVerificationPurpose = "v"
	PasswordResetPurpose     = "r"
)

var verificationMutex sync.Mutex
var verificationMap map[string]verificationValue

const verificationMapMaxSize = 20000

var VerificationValidMinutes = 10

const storeVerificationCodeScript = `
redis.call('HSET', KEYS[1], 'code', ARGV[1], 'attempts', 0)
redis.call('EXPIRE', KEYS[1], ARGV[2])
return 1
`

const consumeVerificationCodeScript = `
local code = redis.call('HGET', KEYS[1], 'code')
if not code then return 0 end
if code == ARGV[1] then redis.call('DEL', KEYS[1]); return 1 end
if redis.call('HINCRBY', KEYS[1], 'attempts', 1) >= 5 then redis.call('DEL', KEYS[1]) end
return 0
`

func verificationStoreKey(key, purpose string) string {
	sum := sha256.Sum256([]byte(purpose + ":" + key))
	return "verification:v2:" + hex.EncodeToString(sum[:])
}

func GenerateVerificationCode(length int) string {
	code := uuid.New().String()
	code = strings.Replace(code, "-", "", -1)
	if length == 0 {
		return code
	}
	return code[:length]
}

func RegisterVerificationCodeWithKey(key string, code string, purpose string) error {
	sum := sha256.Sum256([]byte(code))
	digest := hex.EncodeToString(sum[:])
	if RedisEnabled {
		if RDB == nil {
			return errors.New("verification store is unavailable")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return RDB.Eval(ctx, storeVerificationCodeScript, []string{verificationStoreKey(key, purpose)}, digest, VerificationValidMinutes*60).Err()
	}
	verificationMutex.Lock()
	defer verificationMutex.Unlock()
	removeExpiredPairs()
	if _, exists := verificationMap[purpose+key]; !exists && len(verificationMap) >= verificationMapMaxSize {
		return errors.New("verification store is full")
	}
	verificationMap[purpose+key] = verificationValue{
		code: digest,
		time: time.Now(),
	}
	return nil
}

// VerifyCodeWithKey atomically consumes a correct code. Five incorrect guesses
// invalidate it. Redis-enabled deployments never fall back to process memory.
func VerifyCodeWithKey(key string, code string, purpose string) bool {
	sum := sha256.Sum256([]byte(code))
	digest := hex.EncodeToString(sum[:])
	if RedisEnabled {
		if RDB == nil {
			return false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		accepted, err := RDB.Eval(ctx, consumeVerificationCodeScript, []string{verificationStoreKey(key, purpose)}, digest).Int64()
		return err == nil && accepted == 1
	}
	verificationMutex.Lock()
	defer verificationMutex.Unlock()
	value, okay := verificationMap[purpose+key]
	now := time.Now()
	if !okay || int(now.Sub(value.time).Seconds()) >= VerificationValidMinutes*60 {
		delete(verificationMap, purpose+key)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(digest), []byte(value.code)) == 1 {
		delete(verificationMap, purpose+key)
		return true
	}
	value.attempts++
	if value.attempts >= 5 {
		delete(verificationMap, purpose+key)
	} else {
		verificationMap[purpose+key] = value
	}
	return false
}

func DeleteKey(key string, purpose string) {
	if RedisEnabled {
		if RDB != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = RDB.Del(ctx, verificationStoreKey(key, purpose)).Err()
		}
		return
	}
	verificationMutex.Lock()
	defer verificationMutex.Unlock()
	delete(verificationMap, purpose+key)
}

// no lock inside, so the caller must lock the verificationMap before calling!
func removeExpiredPairs() {
	now := time.Now()
	for key := range verificationMap {
		if int(now.Sub(verificationMap[key].time).Seconds()) >= VerificationValidMinutes*60 {
			delete(verificationMap, key)
		}
	}
}

func init() {
	verificationMutex.Lock()
	defer verificationMutex.Unlock()
	verificationMap = make(map[string]verificationValue)
}
