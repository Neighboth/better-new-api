package model

import (
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type repeatedRequestWindow struct {
	Times []int64
}

var repeatedRequests = struct {
	sync.Mutex
	windows map[string]repeatedRequestWindow
}{windows: map[string]repeatedRequestWindow{}}

// RecordRepeatedModelRequest retains fingerprints and observed times, never
// private prompt text. Twenty identical requests in ten minutes warrants review,
// not an automatic restriction: benchmarks and retries can be legitimate.
func RecordRepeatedModelRequest(userID int, username, ip string, body []byte) {
	if DB == nil || userID <= 0 || len(body) == 0 || len(body) > 4*1024*1024 {
		return
	}
	var payload map[string]any
	if common.Unmarshal(body, &payload) != nil {
		return
	}
	modelName, _ := payload["model"].(string)
	if modelName == "" {
		return
	}
	canonical, err := common.Marshal(payload)
	if err != nil {
		return
	}
	hash := common.Sha256(canonical)
	key := fmt.Sprintf("%d:%s", userID, hash)
	now := time.Now().Unix()
	repeatedRequests.Lock()
	if len(repeatedRequests.windows) >= 8192 {
		for key, window := range repeatedRequests.windows {
			if len(window.Times) == 0 || window.Times[len(window.Times)-1] < now-600 {
				delete(repeatedRequests.windows, key)
			}
		}
		if len(repeatedRequests.windows) >= 8192 {
			repeatedRequests.Unlock()
			return
		}
	}
	window := repeatedRequests.windows[key]
	kept := window.Times[:0]
	for _, timestamp := range window.Times {
		if timestamp >= now-600 {
			kept = append(kept, timestamp)
		}
	}
	window.Times = append(kept, now)
	if len(window.Times) > 200 {
		window.Times = window.Times[len(window.Times)-200:]
	}
	repeatedRequests.windows[key] = window
	times := append([]int64(nil), window.Times...)
	repeatedRequests.Unlock()
	if len(times) < 20 {
		return
	}
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId: userID, Username: username, IP: ip, EventType: "repeated_model_request",
		Severity: SuspiciousSeverityMedium, RiskScore: 45, RiskFactors: "identical_model_request_burst",
		Details:     fmt.Sprintf("%d identical requests for %s within ten minutes; review retries or automation.", len(times), modelName),
		DetailsData: encodeSuspiciousDetails(SuspiciousDetailsPayload{Key: "repeated_model_request", Args: map[string]any{"model": modelName, "request_sha256": hash, "count": len(times), "observed_at": times, "window_seconds": 600}}),
		Status:      SuspiciousStatusOpen, CreatedAt: now,
	}, now-600)
}
