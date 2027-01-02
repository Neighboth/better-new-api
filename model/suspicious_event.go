package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	SuspiciousEventMultiAccountIP      = "multi_account_ip"
	SuspiciousEventBannedIPEvasion     = "banned_ip_evasion"
	SuspiciousEventRapidSignupIP       = "rapid_signup_ip"
	SuspiciousEventViolationBurst      = "violation_burst"
	SuspiciousEventQuotaHopping        = "quota_exhaustion_hopping"
	SuspiciousEventPromptSimilarity    = "similar_prompt_pattern"
	SuspiciousEventCrossIPContinuation = "cross_ip_conversation_hopping"
	SuspiciousEventReferralAbuse       = "referral_abuse"
	SuspiciousEventCredentialStuffing  = "credential_stuffing"
	SuspiciousEventTokenIPSharing      = "token_ip_sharing"
	SuspiciousEventRapidIPHopping      = "rapid_ip_hopping"
	SuspiciousEventRedemptionAbuse     = "redemption_abuse"
	SuspiciousEventErrorBurstProbing   = "error_burst_probing"

	SuspiciousSeverityLow      = "low"
	SuspiciousSeverityMedium   = "medium"
	SuspiciousSeverityHigh     = "high"
	SuspiciousSeverityCritical = "critical"

	SuspiciousStatusOpen      = "open"
	SuspiciousStatusReviewed  = "reviewed"
	SuspiciousStatusDismissed = "dismissed"
)

type UserIPActivity struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId      int    `json:"user_id" gorm:"index:idx_uip_user_ip,priority:1;not null"`
	Username    string `json:"username" gorm:"type:varchar(64);index"`
	IP          string `json:"ip" gorm:"type:varchar(64);index:idx_uip_user_ip,priority:2;index:idx_uip_ip"`
	UserAgent   string `json:"user_agent" gorm:"type:varchar(255)"`
	Action      string `json:"action" gorm:"type:varchar(32);index"` // login | register | api
	SeenCount   int    `json:"seen_count" gorm:"default:1"`
	FirstSeenAt int64  `json:"first_seen_at" gorm:"type:bigint;index"`
	LastSeenAt  int64  `json:"last_seen_at" gorm:"type:bigint;index"`
}

type SuspiciousEvent struct {
	Id               int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId           int    `json:"user_id" gorm:"index;not null"`
	Username         string `json:"username" gorm:"type:varchar(64);index"`
	UserEmail        string `json:"user_email,omitempty" gorm:"-"`
	EventType        string `json:"event_type" gorm:"type:varchar(48);index"`
	Severity         string `json:"severity" gorm:"type:varchar(16);index"`
	RiskScore        int    `json:"risk_score" gorm:"default:0;index"`
	RiskFactors      string `json:"risk_factors" gorm:"type:text"`
	IP               string `json:"ip" gorm:"type:varchar(64);index"`
	RelatedUserIds   string `json:"related_user_ids" gorm:"type:varchar(512)"`
	RelatedUsernames string `json:"related_usernames" gorm:"type:text"`
	Details          string `json:"details" gorm:"type:text"`
	DetailsData      string `json:"details_data,omitempty" gorm:"type:text"`
	Status           string `json:"status" gorm:"type:varchar(24);index"` // open | reviewed | dismissed
	ReviewedBy       int    `json:"reviewed_by" gorm:"default:0"`
	ReviewedAt       int64  `json:"reviewed_at" gorm:"type:bigint;default:0"`
	CreatedAt        int64  `json:"created_at" gorm:"type:bigint;index"`
}

type SuspiciousDetailsSignal struct {
	Key  string         `json:"key"`
	Args map[string]any `json:"args,omitempty"`
}

// SuspiciousDetailsPayload is stored as JSON in SuspiciousEvent.DetailsData so
// the dashboard can render the details column in the viewer's language. The
// human-readable Details text is kept for backward compatibility and logs.
type SuspiciousDetailsPayload struct {
	Key     string                    `json:"key"`
	Args    map[string]any            `json:"args,omitempty"`
	Signals []SuspiciousDetailsSignal `json:"signals,omitempty"`
}

func encodeSuspiciousDetails(payload SuspiciousDetailsPayload) string {
	encoded, err := common.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(encoded)
}

type SuspiciousIPClusterAccount struct {
	UserId     int      `json:"user_id"`
	Username   string   `json:"username"`
	Email      string   `json:"email,omitempty"`
	Status     int      `json:"status"`
	Role       int      `json:"role"`
	LastSeenAt int64    `json:"last_seen_at"`
	SeenCount  int      `json:"seen_count"`
	IPs        []string `json:"ips,omitempty"`
}

type SuspiciousIPClusterIP struct {
	IP           string `json:"ip"`
	IsIPBanned   bool   `json:"is_ip_banned"`
	AccountCount int    `json:"account_count"`
	LastSeenAt   int64  `json:"last_seen_at"`
}

type SuspiciousIPCluster struct {
	ClusterID    string                       `json:"cluster_id,omitempty"`
	IP           string                       `json:"ip"`
	IPs          []SuspiciousIPClusterIP      `json:"ips,omitempty"`
	AccountCount int                          `json:"account_count"`
	HasBanned    bool                         `json:"has_banned"`
	IsIPBanned   bool                         `json:"is_ip_banned"`
	LastSeenAt   int64                        `json:"last_seen_at"`
	Accounts     []SuspiciousIPClusterAccount `json:"accounts"`
	// RenewedViolationCount is > 0 when the same account group was already
	// handled/ignored and then generated fresh activity.
	RenewedViolationCount int `json:"renewed_violation_count"`
	// signatureAccounts keeps every linked account (including hidden banned
	// or deleted accounts) so the cluster decision key stays stable while the
	// visible account list omits them.
	signatureAccounts []SuspiciousIPClusterAccount
}

// SuspiciousClusterAction stores the operator decision for one connected
// account group. The group key is stable across IP changes because it is built
// from the sorted account IDs, not from the current primary IP.
type SuspiciousClusterAction struct {
	Id                 int    `json:"id" gorm:"primaryKey"`
	ClusterKey         string `json:"cluster_key" gorm:"uniqueIndex;size:255;not null"`
	Action             string `json:"action" gorm:"size:32;not null"` // ignore | quick_action
	Reason             string `json:"reason" gorm:"type:text"`
	ViolationCount     int    `json:"violation_count" gorm:"default:1"`
	LastActionAt       int64  `json:"last_action_at"`
	LastSeenAt         int64  `json:"last_seen_at"`
	CreatedAt          int64  `json:"created_at"`
	UpdatedAt          int64  `json:"updated_at"`
	AllowedUserID      int    `json:"-" gorm:"index"`
	RestrictedUserIDs  string `json:"-" gorm:"type:text"`
	RestrictedActivity string `json:"-" gorm:"type:text"`
}

// Cross-IP conversation continuation & rate-limit hopping ring cache.
type conversationSighting struct {
	UserId    int
	Username  string
	IP        string
	SeenAt    int64
	Snippet   string
	TurnCount int
}

type rateLimitHitInfo struct {
	UserId   int
	Username string
	IP       string
	Reason   string
	HitAt    int64
}

var (
	convAbuseMu       sync.Mutex
	convFingerprints  = map[string]conversationSighting{}
	recentLimitHitMap = map[int]rateLimitHitInfo{}
)

const (
	convFingerprintTTLSec = int64(30 * 60) // 30 min window for cross-account continuation
	rateLimitHitTTLSec    = int64(15 * 60) // 15 min window after hitting rate limit / quota exhaustion
)

// MarkUserRateLimitOrQuotaHit records that a user recently hit a rate limit or
// ran out of quota, boosting risk severity if another account continues the
// exact same conversation (even from a different IP).
func MarkUserRateLimitOrQuotaHit(userId int, username string, ip string, reason string) {
	if userId <= 0 {
		return
	}
	now := time.Now().Unix()
	convAbuseMu.Lock()
	recentLimitHitMap[userId] = rateLimitHitInfo{
		UserId:   userId,
		Username: username,
		IP:       normalizeTrackingIP(ip),
		Reason:   strings.TrimSpace(reason),
		HitAt:    now,
	}
	if len(recentLimitHitMap) > 2048 {
		cutoff := now - rateLimitHitTTLSec
		for k, v := range recentLimitHitMap {
			if v.HitAt < cutoff {
				delete(recentLimitHitMap, k)
			}
		}
	}
	convAbuseMu.Unlock()
}

func extractConversationFingerprintsFromJSON(reqBody []byte) (keys []string, snippet string, turnCount int) {
	if len(reqBody) == 0 {
		return nil, "", 0
	}
	var obj map[string]any
	if common.Unmarshal(reqBody, &obj) != nil {
		return nil, "", 0
	}
	var normalizedTurns []string
	extractText := func(v any) string {
		switch t := v.(type) {
		case string:
			return t
		case []any:
			var parts []string
			for _, it := range t {
				if m, ok := it.(map[string]any); ok {
					if s, ok := m["text"].(string); ok && s != "" {
						parts = append(parts, s)
					} else if s, ok := m["input_text"].(string); ok && s != "" {
						parts = append(parts, s)
					}
				} else if s, ok := it.(string); ok {
					parts = append(parts, s)
				}
			}
			return strings.Join(parts, " ")
		}
		return ""
	}
	normStr := func(s string) string {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		if len(s) > 400 {
			s = s[:400]
		}
		return s
	}

	if msgs, ok := obj["messages"].([]any); ok && len(msgs) > 0 {
		for _, m := range msgs {
			mm, ok := m.(map[string]any)
			if !ok {
				continue
			}
			role, _ := mm["role"].(string)
			if role == "system" || role == "developer" {
				continue
			}
			txt := normStr(extractText(mm["content"]))
			if txt != "" {
				normalizedTurns = append(normalizedTurns, role+":"+txt)
			}
		}
	} else if inp, ok := obj["input"].([]any); ok && len(inp) > 0 {
		for _, item := range inp {
			if im, ok := item.(map[string]any); ok {
				role, _ := im["role"].(string)
				if role == "system" || role == "developer" {
					continue
				}
				txt := normStr(extractText(im["content"]))
				if txt != "" {
					normalizedTurns = append(normalizedTurns, role+":"+txt)
				}
			}
		}
	} else if contents, ok := obj["contents"].([]any); ok && len(contents) > 0 {
		for _, c := range contents {
			if cm, ok := c.(map[string]any); ok {
				role, _ := cm["role"].(string)
				txt := normStr(extractText(cm["parts"]))
				if txt != "" {
					normalizedTurns = append(normalizedTurns, role+":"+txt)
				}
			}
		}
	} else if p, ok := obj["prompt"].(string); ok {
		if txt := normStr(p); len(txt) >= 48 {
			normalizedTurns = append(normalizedTurns, "user:"+txt)
		}
	}

	turnCount = len(normalizedTurns)
	if turnCount == 0 {
		return nil, "", 0
	}

	// Build stable conversation continuation keys:
	// 1. Multi-turn prefix (first 2 turns concatenated) - catches continuing a chat thread on a new account
	if turnCount >= 2 {
		prefix := normalizedTurns[0] + "\x00" + normalizedTurns[1]
		if len(prefix) >= 40 {
			sum := sha256.Sum256([]byte("prefix:" + prefix))
			keys = append(keys, hex.EncodeToString(sum[:16]))
		}
	}
	// 2. Last 2 turns (if >= 3 turns) - catches copying the tail of a thread into a new account
	if turnCount >= 3 {
		tail := normalizedTurns[turnCount-2] + "\x00" + normalizedTurns[turnCount-1]
		if len(tail) >= 40 {
			sum := sha256.Sum256([]byte("tail:" + tail))
			keys = append(keys, hex.EncodeToString(sum[:16]))
		}
	}
	// 3. Single substantial user prompt (>= 64 chars) - catches retrying the exact same prompt after 429/quota exhaustion
	last := normalizedTurns[turnCount-1]
	if len(last) >= 64 {
		sum := sha256.Sum256([]byte("prompt:" + last))
		keys = append(keys, hex.EncodeToString(sum[:16]))
	}
	snippet = last
	if len(snippet) > 90 {
		snippet = snippet[:90] + "..."
	}
	return keys, snippet, turnCount
}

// ObserveRelayConversationForAbuse detects when a different user account (even
// on a completely different IP!) continues the exact same conversation or
// retries the exact same substantial prompt within 30 minutes of another account.
func ObserveRelayConversationForAbuse(userId int, username string, rawIP string, reqBody []byte) {
	if DB == nil || userId <= 0 || len(reqBody) == 0 {
		return
	}
	RecordRepeatedModelRequest(userId, username, normalizeTrackingIP(rawIP), reqBody)
	keys, snippet, turnCount := extractConversationFingerprintsFromJSON(reqBody)
	if len(keys) == 0 {
		return
	}
	now := time.Now().Unix()
	ip := normalizeTrackingIP(rawIP)
	cutoff := now - convFingerprintTTLSec

	var matchedPeer *conversationSighting
	var peerHit *rateLimitHitInfo

	convAbuseMu.Lock()
	// Prune periodically
	if len(convFingerprints) > 4096 {
		for k, v := range convFingerprints {
			if v.SeenAt < cutoff {
				delete(convFingerprints, k)
			}
		}
	}
	for _, k := range keys {
		if prev, exists := convFingerprints[k]; exists && prev.SeenAt >= cutoff && prev.UserId != userId {
			copyPrev := prev
			matchedPeer = &copyPrev
			if hit, hasHit := recentLimitHitMap[prev.UserId]; hasHit && hit.HitAt >= now-rateLimitHitTTLSec {
				copyHit := hit
				peerHit = &copyHit
			}
			break
		}
	}
	// Record current sighting for future detections
	for _, k := range keys {
		convFingerprints[k] = conversationSighting{
			UserId:    userId,
			Username:  username,
			IP:        ip,
			SeenAt:    now,
			Snippet:   snippet,
			TurnCount: turnCount,
		}
	}
	convAbuseMu.Unlock()

	if matchedPeer == nil {
		return
	}

	// Also verify if the prior account currently has zero/exhausted quota
	peerExhausted := false
	var peerUser User
	if DB.Unscoped().Select("id, quota, used_quota, status").Where("id = ?", matchedPeer.UserId).First(&peerUser).Error == nil {
		if peerUser.Quota <= 0 && peerUser.UsedQuota > 0 {
			peerExhausted = true
		}
	}

	riskScore := 70
	factors := []string{"cross_account_conversation_continuation"}
	notes := []string{}
	if ip != "" && matchedPeer.IP != "" && ip != matchedPeer.IP {
		riskScore += 10
		factors = append(factors, "cross_ip_handoff")
		notes = append(notes, fmt.Sprintf("continued identical conversation from different IP (%s -> %s)", matchedPeer.IP, ip))
	} else {
		notes = append(notes, "continued identical conversation across accounts")
	}
	if peerHit != nil {
		riskScore += 20
		factors = append(factors, "post_rate_limit_continuation")
		notes = append(notes, fmt.Sprintf("previous account %s (#%d) hit %s %ds earlier", matchedPeer.Username, matchedPeer.UserId, peerHit.Reason, now-peerHit.HitAt))
	} else if peerExhausted {
		riskScore += 15
		factors = append(factors, "post_quota_exhaustion_continuation")
		notes = append(notes, fmt.Sprintf("previous account %s (#%d) exhausted its quota", matchedPeer.Username, matchedPeer.UserId))
	}
	if turnCount >= 2 {
		riskScore += 5
		factors = append(factors, "multi_turn_thread_match")
	}
	if riskScore > 100 {
		riskScore = 100
	}

	details := fmt.Sprintf("Account %s (#%d) continued an identical conversation thread originally started by %s (#%d) | %s",
		username, userId, matchedPeer.Username, matchedPeer.UserId, strings.Join(notes, "; "))

	detailArgs := map[string]any{
		"username":      username,
		"user_id":       userId,
		"peer_username": matchedPeer.Username,
		"peer_id":       matchedPeer.UserId,
		"cross_ip":      ip != "" && matchedPeer.IP != "" && ip != matchedPeer.IP,
		"prev_ip":       matchedPeer.IP,
		"ip":            ip,
		"turn_count":    turnCount,
	}
	detailSignals := make([]SuspiciousDetailsSignal, 0, 3)
	if ip != "" && matchedPeer.IP != "" && ip != matchedPeer.IP {
		detailSignals = append(detailSignals, SuspiciousDetailsSignal{Key: "cross_ip_handoff"})
	}
	if peerHit != nil {
		detailArgs["peer_hit_reason"] = peerHit.Reason
		detailArgs["peer_hit_seconds"] = now - peerHit.HitAt
		detailSignals = append(detailSignals, SuspiciousDetailsSignal{Key: "post_rate_limit_continuation"})
	} else if peerExhausted {
		detailSignals = append(detailSignals, SuspiciousDetailsSignal{Key: "post_quota_exhaustion_continuation"})
	}
	if turnCount >= 2 {
		detailSignals = append(detailSignals, SuspiciousDetailsSignal{Key: "multi_turn_thread_match"})
	}

	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:           userId,
		Username:         username,
		EventType:        SuspiciousEventCrossIPContinuation,
		Severity:         severityFromRiskScore(riskScore),
		RiskScore:        riskScore,
		RiskFactors:      strings.Join(factors, ","),
		IP:               ip,
		RelatedUserIds:   strconv.Itoa(matchedPeer.UserId),
		RelatedUsernames: fmt.Sprintf("%s (#%d)", matchedPeer.Username, matchedPeer.UserId),
		Details:          details,
		DetailsData: encodeSuspiciousDetails(SuspiciousDetailsPayload{
			Key:     "cross_ip_conversation",
			Args:    detailArgs,
			Signals: detailSignals,
		}),
		Status:    SuspiciousStatusOpen,
		CreatedAt: now,
	}, now-1800)
}

func normalizeTrackingIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	return ip
}

func truncateUA(ua string) string {
	ua = strings.TrimSpace(ua)
	if len(ua) > 250 {
		return ua[:250]
	}
	return ua
}

func severityFromRiskScore(score int) string {
	switch {
	case score >= 85:
		return SuspiciousSeverityCritical
	case score >= 70:
		return SuspiciousSeverityHigh
	case score >= 35:
		return SuspiciousSeverityMedium
	default:
		return SuspiciousSeverityLow
	}
}

func readLogPayloadBytesForFingerprint(reqID string) []byte {
	clean := strings.TrimSpace(reqID)
	if clean == "" {
		return nil
	}
	// Check sharded path first (YYYY-MM-DD/<2hex>/<id>.json)
	if len(clean) >= 8 {
		dateDir := clean[0:4] + "-" + clean[4:6] + "-" + clean[6:8]
		sum := sha256.Sum256([]byte(clean))
		shard := hex.EncodeToString(sum[:1])
		sharded := filepath.Join("uploads", "log_payloads", dateDir, shard, clean+".json")
		if raw, err := os.ReadFile(sharded); err == nil && len(raw) > 0 {
			return raw
		}
	}
	// Legacy flat path
	legacy := filepath.Join("uploads", "log_payloads", clean+".json")
	if raw, err := os.ReadFile(legacy); err == nil && len(raw) > 0 {
		return raw
	}
	return nil
}

// extractRecentPromptFingerprints inspects up to 3 recent log payload files for a user
// to detect copy-pasted/repeated prompt continuation across accounts on the same IP.
func extractRecentPromptFingerprints(userId int, sinceUnix int64) (models map[string]bool, promptPrefixes map[string]bool) {
	models = map[string]bool{}
	promptPrefixes = map[string]bool{}
	if DB == nil || userId <= 0 {
		return
	}
	var logs []struct {
		ModelName string
		RequestId string
	}
	_ = DB.Table("logs").
		Select("model_name, request_id").
		Where("user_id = ? AND type = ? AND created_at >= ?", userId, LogTypeConsume, sinceUnix).
		Order("id DESC").
		Limit(5).
		Scan(&logs).Error
	checkedFiles := 0
	for _, row := range logs {
		if m := strings.TrimSpace(row.ModelName); m != "" {
			models[m] = true
		}
		reqID := strings.TrimSpace(row.RequestId)
		if reqID == "" || checkedFiles >= 3 {
			continue
		}
		checkedFiles++
		raw := readLogPayloadBytesForFingerprint(reqID)
		if len(raw) == 0 {
			continue
		}
		var payload struct {
			Prompt   string `json:"prompt"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if common.Unmarshal(raw, &payload) != nil {
			continue
		}
		txt := strings.TrimSpace(payload.Prompt)
		if txt == "" {
			for i := len(payload.Messages) - 1; i >= 0; i-- {
				if strings.EqualFold(payload.Messages[i].Role, "user") && strings.TrimSpace(payload.Messages[i].Content) != "" {
					txt = strings.TrimSpace(payload.Messages[i].Content)
					break
				}
			}
		}
		norm := strings.ToLower(strings.Join(strings.Fields(txt), " "))
		if len(norm) >= 24 {
			if len(norm) > 80 {
				norm = norm[:80]
			}
			promptPrefixes[norm] = true
		}
	}
	return
}

// RecordBannedIPRegistrationEvent logs a critical alert when a new user registers from a banned IP.
func RecordBannedIPRegistrationEvent(userId int, username string, ip string, banReason string) {
	if DB == nil || userId <= 0 {
		return
	}
	now := time.Now().Unix()
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:      userId,
		Username:    username,
		EventType:   SuspiciousEventBannedIPEvasion,
		Severity:    SuspiciousSeverityCritical,
		RiskScore:   95,
		RiskFactors: "banned_ip_registration",
		IP:          normalizeTrackingIP(ip),
		Details:     fmt.Sprintf("Account registered from banned IP %s (%s) and was automatically suspended indefinitely.", ip, banReason),
		DetailsData: encodeSuspiciousDetails(SuspiciousDetailsPayload{
			Key:  "banned_ip_registration",
			Args: map[string]any{"ip": ip, "reason": banReason},
		}),
		Status:    SuspiciousStatusOpen,
		CreatedAt: now,
	}, now-3600)
}

var apiIPRecordThrottle = struct {
	mu   sync.Mutex
	seen map[string]int64
}{
	seen: make(map[string]int64),
}

// CountRegistrationsFromIP returns how many distinct accounts registered from
// this IP since the given unix timestamp. Registration handlers use it to stop
// automated signup bursts before they create another account.
func CountRegistrationsFromIP(rawIP string, since int64) int64 {
	if DB == nil {
		return 0
	}
	ip := normalizeTrackingIP(rawIP)
	if ip == "" {
		return 0
	}
	var count int64
	_ = DB.Model(&UserIPActivity{}).
		Where("action = ? AND ip = ? AND first_seen_at >= ?", "register", ip, since).
		Count(&count).Error
	return count
}

// RecordUserIPAndDetect records a user's IP activity and evaluates multi-factor
// risk signals so benign shared IPs remain low-risk instead of flooding alerts.
func RecordUserIPAndDetect(userId int, username string, rawIP string, userAgent string, action string) {
	if DB == nil || userId <= 0 {
		return
	}
	ip := normalizeTrackingIP(rawIP)
	if ip == "" {
		return
	}
	now := time.Now().Unix()
	ua := truncateUA(userAgent)
	act := strings.TrimSpace(action)
	if act == "" {
		act = "login"
	}
	if act == "api" {
		key := fmt.Sprintf("%d|%s", userId, ip)
		apiIPRecordThrottle.mu.Lock()
		if len(apiIPRecordThrottle.seen) > 8192 {
			cutoff := now - 60
			for k, ts := range apiIPRecordThrottle.seen {
				if ts < cutoff {
					delete(apiIPRecordThrottle.seen, k)
				}
			}
		}
		if last, ok := apiIPRecordThrottle.seen[key]; ok && now-last < 30 {
			apiIPRecordThrottle.mu.Unlock()
			return
		}
		apiIPRecordThrottle.seen[key] = now
		apiIPRecordThrottle.mu.Unlock()
	}

	var existing UserIPActivity
	err := DB.Where("user_id = ? AND ip = ?", userId, ip).First(&existing).Error
	if err == nil && existing.Id > 0 {
		_ = DB.Model(&UserIPActivity{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
			"username":     username,
			"user_agent":   ua,
			"action":       act,
			"seen_count":   gorm.Expr("seen_count + 1"),
			"last_seen_at": now,
		}).Error
	} else {
		_ = DB.Create(&UserIPActivity{
			UserId:      userId,
			Username:    username,
			IP:          ip,
			UserAgent:   ua,
			Action:      act,
			SeenCount:   1,
			FirstSeenAt: now,
			LastSeenAt:  now,
		}).Error
	}

	// Check all distinct users observed on this IP
	var peers []UserIPActivity
	if err := DB.Where("ip = ? AND user_id != ?", ip, userId).Order("last_seen_at DESC").Limit(25).Find(&peers).Error; err != nil || len(peers) == 0 {
		return
	}

	peerIDs := make([]int, 0, len(peers))
	sameUA := false
	for _, p := range peers {
		peerIDs = append(peerIDs, p.UserId)
		if ua != "" && p.UserAgent != "" && ua == p.UserAgent {
			sameUA = true
		}
	}
	var curUser User
	_ = DB.Unscoped().Select("id, username, archived_username, email, status, quota, used_quota, inviter_id").Where("id = ?", userId).First(&curUser).Error

	var peerUsers []User
	_ = DB.Unscoped().Select("id, username, archived_username, email, status, quota, used_quota, inviter_id").Where("id IN ?", peerIDs).Find(&peerUsers).Error

	bannedPeers := make([]string, 0)
	exhaustedPeers := make([]string, 0)
	selfReferral := false
	allPeerNames := make([]string, 0, len(peers))
	allPeerIDStrs := make([]string, 0, len(peers))
	seenName := map[int]string{}
	peerActivityByUser := map[int]UserIPActivity{}
	for _, p := range peers {
		peerActivityByUser[p.UserId] = p
	}
	// A reviewed, explicitly allowed account is not a restricted account's
	// evasion merely because it keeps using the same IP. Exempt only the exact
	// peers handled by that decision, and only while they have no new activity.
	reviewedPeers := map[int]int64{}
	if curUser.Status == common.UserStatusEnabled {
		var decisions []SuspiciousClusterAction
		if DB.Where("action = ? AND allowed_user_id = ?", "quick_action", userId).Find(&decisions).Error == nil {
			for _, decision := range decisions {
				changed, err := quickActionHasNewRestrictedActivity(decision)
				if err != nil || changed {
					continue
				}
				var ids []int
				if common.UnmarshalJsonStr(decision.RestrictedUserIDs, &ids) != nil {
					continue
				}
				for _, id := range ids {
					if decision.LastActionAt > reviewedPeers[id] {
						reviewedPeers[id] = decision.LastActionAt
					}
				}
			}
		}
	}
	for _, pu := range peerUsers {
		seenName[pu.Id] = pu.Username
		if pu.Status == common.UserStatusBanned || pu.Status == common.UserStatusSuspended {
			seen := peerActivityByUser[pu.Id].LastSeenAt
			if reviewedPeers[pu.Id] == 0 || seen > reviewedPeers[pu.Id] {
				bannedPeers = append(bannedPeers, fmt.Sprintf("%s (#%d)", pu.Username, pu.Id))
			}
		}
		if pu.Quota <= 0 && pu.UsedQuota > 0 {
			if actRow, ok := peerActivityByUser[pu.Id]; ok && now-actRow.LastSeenAt <= 48*3600 {
				exhaustedPeers = append(exhaustedPeers, fmt.Sprintf("%s (#%d)", pu.Username, pu.Id))
			}
		}
		if (curUser.InviterId > 0 && curUser.InviterId == pu.Id) || (pu.InviterId > 0 && pu.InviterId == userId) {
			selfReferral = true
		}
	}
	for _, p := range peers {
		name := seenName[p.UserId]
		if name == "" {
			name = p.Username
		}
		allPeerIDStrs = append(allPeerIDStrs, strconv.Itoa(p.UserId))
		allPeerNames = append(allPeerNames, fmt.Sprintf("%s (#%d)", name, p.UserId))
	}

	riskScore := 20
	factors := make([]string, 0, 6)
	detailNotes := make([]string, 0, 6)
	signals := make([]SuspiciousDetailsSignal, 0, 8)
	eventType := SuspiciousEventMultiAccountIP

	ipBanned := IsIPBanned(ip)
	if ipBanned {
		riskScore += 60
		factors = append(factors, "banned_ip")
		detailNotes = append(detailNotes, "IP is on banned IP list")
		signals = append(signals, SuspiciousDetailsSignal{Key: "banned_ip"})
		eventType = SuspiciousEventBannedIPEvasion
	}
	if len(bannedPeers) > 0 {
		riskScore += 55
		factors = append(factors, "restricted_peer_on_ip")
		detailNotes = append(detailNotes, fmt.Sprintf("shares IP with restricted account(s): %s", strings.Join(bannedPeers, ", ")))
		signals = append(signals, SuspiciousDetailsSignal{Key: "restricted_peers", Args: map[string]any{"names": bannedPeers}})
		eventType = SuspiciousEventBannedIPEvasion
	}
	if len(exhaustedPeers) > 0 {
		riskScore += 40
		factors = append(factors, "quota_exhaustion_hopping")
		detailNotes = append(detailNotes, fmt.Sprintf("active right after quota-exhausted peer(s): %s", strings.Join(exhaustedPeers, ", ")))
		signals = append(signals, SuspiciousDetailsSignal{Key: "quota_exhausted_peers", Args: map[string]any{"names": exhaustedPeers}})
		if eventType == SuspiciousEventMultiAccountIP {
			eventType = SuspiciousEventQuotaHopping
		}
	}
	if selfReferral {
		riskScore += 30
		factors = append(factors, "same_ip_referral_loop")
		detailNotes = append(detailNotes, "inviter/invitee relationship on the same IP")
		signals = append(signals, SuspiciousDetailsSignal{Key: "same_ip_referral"})
	}

	recentSince := now - 6*3600
	curModels, curPrompts := extractRecentPromptFingerprints(userId, recentSince)
	matchedPrompt := false
	matchedModelHandoff := false
	if len(curPrompts) > 0 || len(curModels) > 0 {
		for _, pid := range peerIDs {
			pModels, pPrompts := extractRecentPromptFingerprints(pid, recentSince)
			for pf := range curPrompts {
				if pPrompts[pf] {
					matchedPrompt = true
					break
				}
			}
			if !matchedPrompt && len(exhaustedPeers) > 0 {
				for m := range curModels {
					if pModels[m] {
						matchedModelHandoff = true
						break
					}
				}
			}
			if matchedPrompt {
				break
			}
		}
	}
	if matchedPrompt {
		riskScore += 35
		factors = append(factors, "similar_prompt_pattern")
		detailNotes = append(detailNotes, "identical/similar prompts detected across accounts on this IP")
		signals = append(signals, SuspiciousDetailsSignal{Key: "similar_prompt_pattern"})
		if eventType == SuspiciousEventMultiAccountIP {
			eventType = SuspiciousEventPromptSimilarity
		}
	} else if matchedModelHandoff {
		riskScore += 20
		factors = append(factors, "model_handoff_pattern")
		detailNotes = append(detailNotes, "continued using same model immediately after peer exhausted quota")
		signals = append(signals, SuspiciousDetailsSignal{Key: "model_handoff_pattern"})
	}

	if sameUA {
		riskScore += 15
		factors = append(factors, "identical_user_agent")
		detailNotes = append(detailNotes, "identical browser/client User-Agent")
		signals = append(signals, SuspiciousDetailsSignal{Key: "identical_user_agent"})
	}
	if len(peers) >= 3 {
		riskScore += 15
		factors = append(factors, "high_account_density")
		detailNotes = append(detailNotes, fmt.Sprintf("%d accounts on same IP", len(peers)+1))
		signals = append(signals, SuspiciousDetailsSignal{Key: "high_account_density", Args: map[string]any{"count": len(peers) + 1}})
	}

	dayCutoff := now - 24*3600
	var recentSignups int64
	_ = DB.Model(&UserIPActivity{}).Where("ip = ? AND action = ? AND first_seen_at >= ?", ip, "register", dayCutoff).Count(&recentSignups).Error
	if act == "register" && recentSignups >= 2 {
		riskScore += 25
		factors = append(factors, "rapid_signup_24h")
		detailNotes = append(detailNotes, fmt.Sprintf("%d registrations from this IP in 24h", recentSignups))
		signals = append(signals, SuspiciousDetailsSignal{Key: "rapid_signup_24h", Args: map[string]any{"count": recentSignups}})
		if eventType == SuspiciousEventMultiAccountIP {
			eventType = SuspiciousEventRapidSignupIP
		}
	}

	if riskScore > 100 {
		riskScore = 100
	}
	severity := severityFromRiskScore(riskScore)
	detailsText := fmt.Sprintf("Shared IP %s (%d accounts, action=%s, risk=%d/100)", ip, len(peers)+1, act, riskScore)
	if len(detailNotes) > 0 {
		detailsText += " | Signals: " + strings.Join(detailNotes, "; ")
	}

	dedupCutoff := now - 6*3600
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:           userId,
		Username:         username,
		EventType:        eventType,
		Severity:         severity,
		RiskScore:        riskScore,
		RiskFactors:      strings.Join(factors, ","),
		IP:               ip,
		RelatedUserIds:   strings.Join(allPeerIDStrs, ","),
		RelatedUsernames: strings.Join(allPeerNames, ", "),
		Details:          detailsText,
		DetailsData: encodeSuspiciousDetails(SuspiciousDetailsPayload{
			Key: "shared_ip",
			Args: map[string]any{
				"ip":       ip,
				"accounts": len(peers) + 1,
				"action":   act,
				"risk":     riskScore,
			},
			Signals: signals,
		}),
		Status:    SuspiciousStatusOpen,
		CreatedAt: now,
	}, dedupCutoff)
}

func RecordSuspiciousViolationEvent(userId int, username string, rawIP string, details string) {
	if DB == nil || userId <= 0 {
		return
	}
	now := time.Now().Unix()
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:      userId,
		Username:    username,
		EventType:   SuspiciousEventViolationBurst,
		Severity:    SuspiciousSeverityMedium,
		RiskScore:   50,
		RiskFactors: "policy_violation",
		IP:          normalizeTrackingIP(rawIP),
		Details:     strings.TrimSpace(details),
		Status:      SuspiciousStatusOpen,
		CreatedAt:   now,
	}, now-3600)
}

func recordSuspiciousEventDedup(ev SuspiciousEvent, since int64) {
	var existing SuspiciousEvent
	err := DB.Where("user_id = ? AND ip = ? AND event_type = ? AND created_at >= ?", ev.UserId, ev.IP, ev.EventType, since).
		Order("id DESC").
		First(&existing).Error
	if err == nil && existing.Id > 0 {
		if ev.RiskScore > existing.RiskScore || ev.EventType == "repeated_model_request" {
			_ = DB.Model(&SuspiciousEvent{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
				"severity":          ev.Severity,
				"risk_score":        ev.RiskScore,
				"risk_factors":      ev.RiskFactors,
				"details":           ev.Details,
				"details_data":      ev.DetailsData,
				"related_user_ids":  ev.RelatedUserIds,
				"related_usernames": ev.RelatedUsernames,
			}).Error
		}
		return
	}
	_ = DB.Create(&ev).Error
}

type SuspiciousEventFilter struct {
	EventType string
	Severity  string
	Status    string
	Search    string
	IP        string
	Page      int
	PageSize  int
}

type SuspiciousEventSummary struct {
	OpenCount           int64 `json:"open_count"`
	CriticalCount       int64 `json:"critical_count"`
	MultiAccountIPCount int64 `json:"multi_account_ip_count"`
	BannedEvasionCount  int64 `json:"banned_evasion_count"`
	PendingAppealsCount int64 `json:"pending_appeals_count"`
}

func ListSuspiciousEvents(f SuspiciousEventFilter) ([]*SuspiciousEvent, int64, SuspiciousEventSummary, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 100 {
		f.PageSize = 20
	}
	q := DB.Model(&SuspiciousEvent{})
	// Keep historical records for audit, but remove handled accounts from the
	// active review queue. Soft-deleted users are excluded by the subquery too.
	if f.Status == SuspiciousStatusOpen {
		q = q.Where("user_id IN (?)", DB.Model(&User{}).Select("id").Where("status = ?", common.UserStatusEnabled))
	}
	var observedIPs []string
	if err := DB.Model(&SuspiciousEvent{}).Where("event_type IN ?", ipOnlySuspicionTypes).Distinct("ip").Pluck("ip", &observedIPs).Error; err != nil {
		return nil, 0, SuspiciousEventSummary{}, err
	}
	exempt := make([]string, 0)
	for _, ip := range observedIPs {
		if IsVPNExemptIP(ip) {
			exempt = append(exempt, ip)
		}
	}
	for start := 0; start < len(exempt); start += 400 {
		end := start + 400
		if end > len(exempt) {
			end = len(exempt)
		}
		q = q.Where("NOT (event_type IN ? AND ip IN ?)", ipOnlySuspicionTypes, exempt[start:end])
	}
	q = q.Where("event_type NOT IN ?", []string{"asn", "asn_risk", "datacenter_asn"})

	summaryQuery := q.Session(&gorm.Session{})
	if s := strings.TrimSpace(f.EventType); s != "" && s != "all" {
		q = q.Where("event_type = ?", s)
	}
	if s := strings.TrimSpace(f.Severity); s != "" && s != "all" {
		q = q.Where("severity = ?", s)
	}
	if s := strings.TrimSpace(f.Status); s != "" && s != "all" {
		q = q.Where("status = ?", s)
	}
	if s := strings.TrimSpace(f.IP); s != "" {
		q = q.Where("ip = ?", s)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + s + "%"
		q = q.Where("username LIKE ? OR ip LIKE ? OR related_usernames LIKE ? OR details LIKE ?", like, like, like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, SuspiciousEventSummary{}, err
	}
	var items []*SuspiciousEvent
	orderClause := "CASE severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 ELSE 1 END DESC, risk_score DESC, id DESC"
	if err := q.Order(orderClause).Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&items).Error; err != nil {
		return nil, 0, SuspiciousEventSummary{}, err
	}

	if len(items) > 0 {
		uids := make([]int, 0, len(items))
		seen := map[int]bool{}
		for _, ev := range items {
			if ev.UserId > 0 && !seen[ev.UserId] {
				seen[ev.UserId] = true
				uids = append(uids, ev.UserId)
			}
		}
		if len(uids) > 0 {
			var users []User
			_ = DB.Unscoped().Select("id, email").Where("id IN ?", uids).Find(&users).Error
			emailMap := map[int]string{}
			for _, u := range users {
				emailMap[u.Id] = u.Email
			}
			for _, ev := range items {
				ev.UserEmail = emailMap[ev.UserId]
			}
		}
	}

	var summary SuspiciousEventSummary
	_ = summaryQuery.Session(&gorm.Session{}).Where("status = ?", SuspiciousStatusOpen).Count(&summary.OpenCount).Error
	_ = summaryQuery.Session(&gorm.Session{}).Where("status = ? AND severity IN ?", SuspiciousStatusOpen, []string{SuspiciousSeverityCritical, SuspiciousSeverityHigh}).Count(&summary.CriticalCount).Error
	_ = summaryQuery.Session(&gorm.Session{}).Where("status = ? AND event_type = ?", SuspiciousStatusOpen, SuspiciousEventBannedIPEvasion).Count(&summary.BannedEvasionCount).Error
	if DB.Migrator().HasTable(&IPBanAppeal{}) {
		_ = DB.Model(&IPBanAppeal{}).Where("status = ?", IPBanAppealStatusPending).Count(&summary.PendingAppealsCount).Error
	}

	// Count unified multi-account connected clusters
	allClusters, _, _ := buildUnifiedAccountIPClusters("")
	summary.MultiAccountIPCount = int64(len(allClusters))

	return items, total, summary, nil
}

// buildUnifiedAccountIPClusters merges linked accounts that share multiple
// different IP addresses into ONE connected-component cluster via Union-Find,
// so the same group of accounts appearing across IP1 and IP2 never splits into
// separate boxes.
func buildUnifiedAccountIPClusters(search string) ([]SuspiciousIPCluster, int64, error) {
	if DB == nil {
		return nil, 0, nil
	}
	// Step 1: find all shared IPs with >= 2 distinct accounts
	var sharedIPRows []struct {
		IP string
	}
	if err := DB.Model(&UserIPActivity{}).
		Select("ip").
		Group("ip").
		Having("COUNT(DISTINCT user_id) >= 2").
		Scan(&sharedIPRows).Error; err != nil {
		return nil, 0, err
	}
	if len(sharedIPRows) == 0 {
		return []SuspiciousIPCluster{}, 0, nil
	}

	sharedIPs := make([]string, 0, len(sharedIPRows))
	for _, r := range sharedIPRows {
		if strings.TrimSpace(r.IP) != "" {
			sharedIPs = append(sharedIPs, r.IP)
		}
	}
	var acts []UserIPActivity
	if err := DB.Where("ip IN ?", sharedIPs).Order("last_seen_at DESC").Find(&acts).Error; err != nil {
		return nil, 0, err
	}
	if len(acts) == 0 {
		return []SuspiciousIPCluster{}, 0, nil
	}

	// Load user metadata and admin-used IPs before linking accounts. Admin
	// activity is trusted operator activity: neither the admin account nor IPs
	// an admin uses belong in suspicious cluster boxes, and admin activity
	// must not connect ordinary users into one cluster.
	allUIDs := make([]int, 0, len(acts))
	seenUIDs := map[int]bool{}
	for _, a := range acts {
		if !seenUIDs[a.UserId] {
			seenUIDs[a.UserId] = true
			allUIDs = append(allUIDs, a.UserId)
		}
	}
	userMap := map[int]User{}
	if len(allUIDs) > 0 {
		var users []User
		_ = DB.Unscoped().Select("id, username, archived_username, email, status, role, deleted_at").Where("id IN ?", allUIDs).Find(&users).Error
		for _, u := range users {
			userMap[u.Id] = u
		}
	}
	adminIPSet := map[string]bool{}
	var adminIDs []int
	_ = DB.Unscoped().Model(&User{}).Where("role >= ?", common.RoleAdminUser).Pluck("id", &adminIDs).Error
	if len(adminIDs) > 0 {
		var adminIPs []string
		_ = DB.Model(&UserIPActivity{}).Where("user_id IN ?", adminIDs).Distinct("ip").Pluck("ip", &adminIPs).Error
		for _, ip := range adminIPs {
			if strings.TrimSpace(ip) != "" {
				adminIPSet[ip] = true
			}
		}
	}
	clusteringActs := make([]UserIPActivity, 0, len(acts))
	for _, a := range acts {
		if u, ok := userMap[a.UserId]; ok && u.Role >= common.RoleAdminUser {
			continue
		}
		if adminIPSet[a.IP] || IsVPNExemptIP(a.IP) {
			continue
		}
		clusteringActs = append(clusteringActs, a)
	}
	acts = clusteringActs
	if len(acts) == 0 {
		return []SuspiciousIPCluster{}, 0, nil
	}

	// Union-Find over user_id nodes connected by shared IPs
	parent := map[int]int{}
	var find func(int) int
	find = func(x int) int {
		if p, ok := parent[x]; !ok || p == x {
			parent[x] = x
			return x
		} else {
			root := find(p)
			parent[x] = root
			return root
		}
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}

	ipToUsers := map[string][]int{}
	for _, a := range acts {
		find(a.UserId)
		ipToUsers[a.IP] = append(ipToUsers[a.IP], a.UserId)
	}
	for _, uids := range ipToUsers {
		for i := 1; i < len(uids); i++ {
			union(uids[0], uids[i])
		}
	}

	// Group activities by connected-component root
	type compBucket struct {
		root     int
		ipMap    map[string]*SuspiciousIPClusterIP
		ipUsers  map[string]map[int]bool
		accMap   map[int]*SuspiciousIPClusterAccount
		accIPSet map[int]map[string]bool
		lastSeen int64
	}
	buckets := map[int]*compBucket{}
	for _, a := range acts {
		root := find(a.UserId)
		b := buckets[root]
		if b == nil {
			b = &compBucket{
				root:     root,
				ipMap:    map[string]*SuspiciousIPClusterIP{},
				ipUsers:  map[string]map[int]bool{},
				accMap:   map[int]*SuspiciousIPClusterAccount{},
				accIPSet: map[int]map[string]bool{},
			}
			buckets[root] = b
		}
		if a.LastSeenAt > b.lastSeen {
			b.lastSeen = a.LastSeenAt
		}
		ipEntry := b.ipMap[a.IP]
		if ipEntry == nil {
			ipEntry = &SuspiciousIPClusterIP{
				IP:         a.IP,
				IsIPBanned: IsIPBanned(a.IP),
				LastSeenAt: a.LastSeenAt,
			}
			b.ipMap[a.IP] = ipEntry
			b.ipUsers[a.IP] = map[int]bool{}
		}
		if a.LastSeenAt > ipEntry.LastSeenAt {
			ipEntry.LastSeenAt = a.LastSeenAt
		}
		b.ipUsers[a.IP][a.UserId] = true

		acc := b.accMap[a.UserId]
		if acc == nil {
			u := userMap[a.UserId]
			name := u.Username
			if name == "" {
				name = a.Username
			}
			acc = &SuspiciousIPClusterAccount{
				UserId:     a.UserId,
				Username:   name,
				Email:      u.Email,
				Status:     u.Status,
				Role:       u.Role,
				LastSeenAt: a.LastSeenAt,
				SeenCount:  0,
			}
			b.accMap[a.UserId] = acc
			b.accIPSet[a.UserId] = map[string]bool{}
		}
		acc.SeenCount += a.SeenCount
		if a.LastSeenAt > acc.LastSeenAt {
			acc.LastSeenAt = a.LastSeenAt
		}
		b.accIPSet[a.UserId][a.IP] = true
	}

	needle := strings.ToLower(strings.TrimSpace(search))
	clusters := make([]SuspiciousIPCluster, 0, len(buckets))
	for _, b := range buckets {
		ips := make([]SuspiciousIPClusterIP, 0, len(b.ipMap))
		anyIPBanned := false
		for ip, item := range b.ipMap {
			item.AccountCount = len(b.ipUsers[ip])
			if item.IsIPBanned {
				anyIPBanned = true
			}
			ips = append(ips, *item)
		}
		sort.Slice(ips, func(i, j int) bool {
			if ips[i].AccountCount != ips[j].AccountCount {
				return ips[i].AccountCount > ips[j].AccountCount
			}
			return ips[i].LastSeenAt > ips[j].LastSeenAt
		})

		allAccounts := make([]SuspiciousIPClusterAccount, 0, len(b.accMap))
		accounts := make([]SuspiciousIPClusterAccount, 0, len(b.accMap))
		hasBanned := false
		for uid, acc := range b.accMap {
			if acc.Status == common.UserStatusBanned || acc.Status == common.UserStatusSuspended {
				hasBanned = true
			}
			accIPs := make([]string, 0, len(b.accIPSet[uid]))
			for ip := range b.accIPSet[uid] {
				accIPs = append(accIPs, ip)
			}
			sort.Strings(accIPs)
			acc.IPs = accIPs
			allAccounts = append(allAccounts, *acc)
			// Banned and soft-deleted accounts stay in the cluster signature
			// and account count but are not shown as account cards.
			u, ok := userMap[uid]
			if !ok || u.Status != common.UserStatusEnabled || u.DeletedAt.Valid {
				continue
			}
			accounts = append(accounts, *acc)
		}
		sort.Slice(allAccounts, func(i, j int) bool {
			return allAccounts[i].LastSeenAt > allAccounts[j].LastSeenAt
		})
		sort.Slice(accounts, func(i, j int) bool {
			return accounts[i].LastSeenAt > accounts[j].LastSeenAt
		})

		if needle != "" {
			matched := false
			for _, ipItem := range ips {
				if strings.Contains(strings.ToLower(ipItem.IP), needle) {
					matched = true
					break
				}
			}
			if !matched {
				for _, acc := range accounts {
					if strings.Contains(strings.ToLower(acc.Username), needle) ||
						strings.Contains(strings.ToLower(acc.Email), needle) ||
						strconv.Itoa(acc.UserId) == needle {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}

		// A cluster whose every linked account is banned or deleted has no one
		// left to act on; the operator already handled it, so hide it instead of
		// leaving an IP-only box on the page.
		if len(allAccounts) < 2 || len(accounts) < 2 {
			continue
		}
		primaryIP := ""
		if len(ips) > 0 {
			primaryIP = ips[0].IP
		}
		clusters = append(clusters, SuspiciousIPCluster{
			ClusterID:         fmt.Sprintf("cluster-%d", b.root),
			IP:                primaryIP,
			IPs:               ips,
			AccountCount:      len(allAccounts),
			HasBanned:         hasBanned,
			IsIPBanned:        anyIPBanned,
			LastSeenAt:        b.lastSeen,
			Accounts:          accounts,
			signatureAccounts: allAccounts,
		})
	}

	clusters = applyClusterActionVisibility(clusters)

	sort.Slice(clusters, func(i, j int) bool {
		// Prioritize clusters with banned accounts/IPs, then largest account count, then most recent
		iHot := clusters[i].HasBanned || clusters[i].IsIPBanned
		jHot := clusters[j].HasBanned || clusters[j].IsIPBanned
		if iHot != jHot {
			return iHot
		}
		if clusters[i].AccountCount != clusters[j].AccountCount {
			return clusters[i].AccountCount > clusters[j].AccountCount
		}
		return clusters[i].LastSeenAt > clusters[j].LastSeenAt
	})

	return clusters, int64(len(clusters)), nil
}

func ListSuspiciousIPClusters(search string, page int, pageSize int) ([]SuspiciousIPCluster, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 15
	}
	all, total, err := buildUnifiedAccountIPClusters(search)
	if err != nil {
		return nil, 0, err
	}
	start := (page - 1) * pageSize
	if start > len(all) {
		start = len(all)
	}
	end := start + pageSize
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

// Cluster keys are stored in a varchar(255) unique column on every supported
// database, so larger account sets must be represented by a bounded digest.
const maxSuspiciousClusterKeyLen = 255

func boundClusterKey(key string) string {
	if len(key) <= maxSuspiciousClusterKeyLen {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "h:" + hex.EncodeToString(sum[:])
}

// ClusterSignature builds a stable key from the account set, independent of
// which IP happens to be primary on a given day. Small clusters keep the
// readable legacy key; large clusters use a SHA-256 digest so the key always
// fits the 255-character column.
func ClusterSignature(accounts []SuspiciousIPClusterAccount) string {
	ids := make([]int, 0, len(accounts))
	for _, account := range accounts {
		if account.UserId > 0 {
			ids = append(ids, account.UserId)
		}
	}
	sort.Ints(ids)
	parts := make([]string, 0, len(ids))
	lastId := 0
	for _, id := range ids {
		if len(parts) > 0 && id == lastId {
			continue
		}
		lastId = id
		parts = append(parts, strconv.Itoa(id))
	}
	return boundClusterKey("u:" + strings.Join(parts, ","))
}

func applyClusterActionVisibility(clusters []SuspiciousIPCluster) []SuspiciousIPCluster {
	if DB == nil || len(clusters) == 0 {
		return clusters
	}
	var actions []SuspiciousClusterAction
	if err := DB.Find(&actions).Error; err != nil {
		return clusters
	}
	byKey := make(map[string]SuspiciousClusterAction, len(actions))
	for _, action := range actions {
		normalized := boundClusterKey(action.ClusterKey)
		if prev, ok := byKey[normalized]; ok && prev.Id > action.Id {
			continue
		}
		byKey[normalized] = action
	}
	visible := make([]SuspiciousIPCluster, 0, len(clusters))
	for _, cluster := range clusters {
		keyAccounts := cluster.signatureAccounts
		if len(keyAccounts) == 0 {
			keyAccounts = cluster.Accounts
		}
		key := ClusterSignature(keyAccounts)
		cluster.ClusterID = key
		if action, ok := byKey[key]; ok {
			// A quick action intentionally suspends every other account and
			// warns the remaining non-suspended one. Its continued normal
			// activity is already reviewed, so it must not bring the same
			// cluster back as a renewed violation. Fresh activity from a
			// restricted account, or a newly linked account (which changes the
			// signature/key), is genuinely new evidence and reappears.
			if action.Action == "quick_action" {
				renewedEvidence, err := quickActionHasNewRestrictedActivity(action)
				if err != nil {
					renewedEvidence = true
				}
				for _, account := range keyAccounts {
					restricted := account.Status == common.UserStatusBanned || account.Status == common.UserStatusSuspended
					if restricted && account.LastSeenAt > action.LastActionAt {
						renewedEvidence = true
						break
					}
				}
				if !renewedEvidence {
					continue
				}
			} else if cluster.LastSeenAt <= action.LastActionAt {
				// Ignored clusters stay hidden until the same accounts produce
				// fresh activity.
				continue
			}
			cluster.RenewedViolationCount = action.ViolationCount
		}
		visible = append(visible, cluster)
	}
	return visible
}

// RecordSuspiciousClusterAction stores or refreshes the decision for a cluster.
func RecordSuspiciousClusterAction(clusterKey, action, reason string, lastSeenAt int64) error {
	return RecordSuspiciousClusterDecision(clusterKey, action, reason, lastSeenAt, 0, nil)
}

func RecordSuspiciousClusterDecision(clusterKey, action, reason string, lastSeenAt int64, allowedUserID int, restrictedUserIDs []int) error {
	clusterKey = boundClusterKey(strings.TrimSpace(clusterKey))
	action = strings.TrimSpace(action)
	if clusterKey == "" || action == "" {
		return errors.New("invalid cluster action")
	}
	now := time.Now().Unix()
	encoded, err := common.Marshal(restrictedUserIDs)
	if err != nil {
		return err
	}
	activity, err := restrictedAccountActivityCounts(restrictedUserIDs)
	if err != nil {
		return err
	}
	encodedActivity, err := common.Marshal(activity)
	if err != nil {
		return err
	}
	result := DB.Model(&SuspiciousClusterAction{}).
		Where("cluster_key = ?", clusterKey).
		Updates(map[string]interface{}{
			"action":              action,
			"reason":              strings.TrimSpace(reason),
			"violation_count":     gorm.Expr("violation_count + 1"),
			"last_action_at":      now,
			"last_seen_at":        lastSeenAt,
			"updated_at":          now,
			"allowed_user_id":     allowedUserID,
			"restricted_user_ids": string(encoded),
			"restricted_activity": string(encodedActivity),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return nil
	}
	return DB.Create(&SuspiciousClusterAction{
		ClusterKey:         clusterKey,
		Action:             action,
		Reason:             strings.TrimSpace(reason),
		ViolationCount:     1,
		LastActionAt:       now,
		LastSeenAt:         lastSeenAt,
		CreatedAt:          now,
		UpdatedAt:          now,
		AllowedUserID:      allowedUserID,
		RestrictedUserIDs:  string(encoded),
		RestrictedActivity: string(encodedActivity),
	}).Error
}

// Counters retain fresh attempts within the same timestamp second. Failures
// never grant an exemption; old decisions without counters keep timestamp rules.
func quickActionHasNewRestrictedActivity(action SuspiciousClusterAction) (bool, error) {
	var baseline map[int]int64
	if action.RestrictedActivity == "" {
		return false, nil
	}
	if err := common.UnmarshalJsonStr(action.RestrictedActivity, &baseline); err != nil {
		return false, err
	}
	ids := make([]int, 0, len(baseline))
	for id := range baseline {
		ids = append(ids, id)
	}
	current, err := restrictedAccountActivityCounts(ids)
	if err != nil {
		return false, err
	}
	for id, count := range current {
		if count > baseline[id] {
			return true, nil
		}
	}
	return false, nil
}

func restrictedAccountActivityCounts(ids []int) (map[int]int64, error) {
	counts := make(map[int]int64, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	for _, id := range ids {
		counts[id] = 0
	}
	var rows []struct {
		UserID int
		Count  int64
	}
	err := DB.Model(&UserIPActivity{}).Select("user_id, SUM(seen_count) AS count").Where("user_id IN ?", ids).Group("user_id").Scan(&rows).Error
	for _, row := range rows {
		counts[row.UserID] = row.Count
	}
	return counts, err
}

func UpdateSuspiciousEventStatus(id int, status string, adminId int) error {
	return DB.Model(&SuspiciousEvent{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status":      status,
		"reviewed_by": adminId,
		"reviewed_at": time.Now().Unix(),
	}).Error
}
