package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	SuspiciousEventMultiAccountIP   = "multi_account_ip"
	SuspiciousEventBannedIPEvasion  = "banned_ip_evasion"
	SuspiciousEventRapidSignupIP    = "rapid_signup_ip"
	SuspiciousEventViolationBurst   = "violation_burst"
	SuspiciousEventQuotaHopping     = "quota_exhaustion_hopping"
	SuspiciousEventPromptSimilarity = "similar_prompt_pattern"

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
	Status           string `json:"status" gorm:"type:varchar(24);index"` // open | reviewed | dismissed
	ReviewedBy       int    `json:"reviewed_by" gorm:"default:0"`
	ReviewedAt       int64  `json:"reviewed_at" gorm:"type:bigint;default:0"`
	CreatedAt        int64  `json:"created_at" gorm:"type:bigint;index"`
}

type SuspiciousIPClusterAccount struct {
	UserId     int    `json:"user_id"`
	Username   string `json:"username"`
	Email      string `json:"email,omitempty"`
	Status     int    `json:"status"`
	Role       int    `json:"role"`
	LastSeenAt int64  `json:"last_seen_at"`
	SeenCount  int    `json:"seen_count"`
}

type SuspiciousIPCluster struct {
	IP           string                       `json:"ip"`
	AccountCount int                          `json:"account_count"`
	HasBanned    bool                         `json:"has_banned"`
	IsIPBanned   bool                         `json:"is_ip_banned"`
	LastSeenAt   int64                        `json:"last_seen_at"`
	Accounts     []SuspiciousIPClusterAccount `json:"accounts"`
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
		p := filepath.Join("uploads", "log_payloads", reqID+".json")
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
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
		Status:      SuspiciousStatusOpen,
		CreatedAt:   now,
	}, now-3600)
}

// RecordUserIPAndDetect records a user's IP activity and evaluates multi-factor
// risk signals (banned/suspended peer evasion, quota-exhaustion account hopping,
// shared prompt/model burst handoff, self-referral on same IP, rapid signup
// velocity, and identical User-Agent fingerprint) so benign shared IPs (family/office)
// remain low-risk instead of flooding high-severity alerts.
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

	var existing UserIPActivity
	err := DB.Where("user_id = ? AND ip = ?", userId, ip).First(&existing).Error
	if err == nil && existing.Id > 0 {
		_ = DB.Model(&UserIPActivity{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
			"username":     username,
			"user_agent":   ua,
			"action":       act,
			"seen_count":   existing.SeenCount + 1,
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
	_ = DB.Unscoped().Select("id, username, email, status, quota, used_quota, inviter_id").Where("id = ?", userId).First(&curUser).Error

	var peerUsers []User
	_ = DB.Unscoped().Select("id, username, email, status, quota, used_quota, inviter_id").Where("id IN ?", peerIDs).Find(&peerUsers).Error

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
	for _, pu := range peerUsers {
		seenName[pu.Id] = pu.Username
		if pu.Status == common.UserStatusBanned || pu.Status == common.UserStatusSuspended {
			bannedPeers = append(bannedPeers, fmt.Sprintf("%s (#%d)", pu.Username, pu.Id))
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

	// Evaluate multi-factor risk score
	riskScore := 20 // baseline for shared IP alone => LOW risk
	factors := make([]string, 0, 6)
	detailNotes := make([]string, 0, 6)
	eventType := SuspiciousEventMultiAccountIP

	ipBanned := IsIPBanned(ip)
	if ipBanned {
		riskScore += 60
		factors = append(factors, "banned_ip")
		detailNotes = append(detailNotes, "IP is on banned IP list")
		eventType = SuspiciousEventBannedIPEvasion
	}
	if len(bannedPeers) > 0 {
		riskScore += 55
		factors = append(factors, "restricted_peer_on_ip")
		detailNotes = append(detailNotes, fmt.Sprintf("shares IP with restricted account(s): %s", strings.Join(bannedPeers, ", ")))
		eventType = SuspiciousEventBannedIPEvasion
	}
	if len(exhaustedPeers) > 0 {
		riskScore += 40
		factors = append(factors, "quota_exhaustion_hopping")
		detailNotes = append(detailNotes, fmt.Sprintf("active right after quota-exhausted peer(s): %s", strings.Join(exhaustedPeers, ", ")))
		if eventType == SuspiciousEventMultiAccountIP {
			eventType = SuspiciousEventQuotaHopping
		}
	}
	if selfReferral {
		riskScore += 30
		factors = append(factors, "same_ip_referral_loop")
		detailNotes = append(detailNotes, "inviter/invitee relationship on the same IP")
	}

	// Check prompt / model handoff similarity across same-IP peers (last 6h)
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
		if eventType == SuspiciousEventMultiAccountIP {
			eventType = SuspiciousEventPromptSimilarity
		}
	} else if matchedModelHandoff {
		riskScore += 20
		factors = append(factors, "model_handoff_pattern")
		detailNotes = append(detailNotes, "continued using same model immediately after peer exhausted quota")
	}

	if sameUA {
		riskScore += 15
		factors = append(factors, "identical_user_agent")
		detailNotes = append(detailNotes, "identical browser/client User-Agent")
	}
	if len(peers) >= 3 {
		riskScore += 15
		factors = append(factors, "high_account_density")
		detailNotes = append(detailNotes, fmt.Sprintf("%d accounts on same IP", len(peers)+1))
	}

	// Rapid multi-signup velocity within 24h
	dayCutoff := now - 24*3600
	var recentSignups int64
	_ = DB.Model(&UserIPActivity{}).Where("ip = ? AND action = ? AND first_seen_at >= ?", ip, "register", dayCutoff).Count(&recentSignups).Error
	if act == "register" && recentSignups >= 2 {
		riskScore += 25
		factors = append(factors, "rapid_signup_24h")
		detailNotes = append(detailNotes, fmt.Sprintf("%d registrations from this IP in 24h", recentSignups))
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
		Status:           SuspiciousStatusOpen,
		CreatedAt:        now,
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
		// Upgrade existing recent event if new risk score is higher
		if ev.RiskScore > existing.RiskScore {
			_ = DB.Model(&SuspiciousEvent{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
				"severity":          ev.Severity,
				"risk_score":        ev.RiskScore,
				"risk_factors":      ev.RiskFactors,
				"details":           ev.Details,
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
}

func ListSuspiciousEvents(f SuspiciousEventFilter) ([]*SuspiciousEvent, int64, SuspiciousEventSummary, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 100 {
		f.PageSize = 20
	}
	q := DB.Model(&SuspiciousEvent{})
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
	// Order strictly by risk tier: critical/high (top) -> medium (middle) -> low (bottom), then newest first.
	orderClause := "CASE severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 ELSE 1 END DESC, risk_score DESC, id DESC"
	if err := q.Order(orderClause).Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&items).Error; err != nil {
		return nil, 0, SuspiciousEventSummary{}, err
	}

	// Populate user emails for every event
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
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ?", SuspiciousStatusOpen).Count(&summary.OpenCount).Error
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ? AND severity IN ?", SuspiciousStatusOpen, []string{SuspiciousSeverityCritical, SuspiciousSeverityHigh}).Count(&summary.CriticalCount).Error
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ? AND event_type = ?", SuspiciousStatusOpen, SuspiciousEventBannedIPEvasion).Count(&summary.BannedEvasionCount).Error

	var sharedIPRows []struct {
		IP string
	}
	_ = DB.Model(&UserIPActivity{}).
		Select("ip").
		Group("ip").
		Having("COUNT(DISTINCT user_id) >= 2").
		Scan(&sharedIPRows).Error
	summary.MultiAccountIPCount = int64(len(sharedIPRows))

	return items, total, summary, nil
}

func ListSuspiciousIPClusters(search string, page int, pageSize int) ([]SuspiciousIPCluster, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 15
	}
	type ipRow struct {
		IP           string
		AccountCount int64
		LastSeenAt   int64
	}
	q := DB.Model(&UserIPActivity{}).
		Select("ip, COUNT(DISTINCT user_id) AS account_count, MAX(last_seen_at) AS last_seen_at").
		Group("ip").
		Having("COUNT(DISTINCT user_id) >= 2")
	if s := strings.TrimSpace(search); s != "" {
		like := "%" + s + "%"
		q = q.Where("ip LIKE ? OR username LIKE ?", like, like)
	}
	var allRows []ipRow
	if err := q.Order("account_count DESC, last_seen_at DESC").Scan(&allRows).Error; err != nil {
		return nil, 0, err
	}
	total := int64(len(allRows))
	start := (page - 1) * pageSize
	if start > len(allRows) {
		start = len(allRows)
	}
	end := start + pageSize
	if end > len(allRows) {
		end = len(allRows)
	}
	slice := allRows[start:end]
	clusters := make([]SuspiciousIPCluster, 0, len(slice))
	for _, r := range slice {
		var acts []UserIPActivity
		_ = DB.Where("ip = ?", r.IP).Order("last_seen_at DESC").Find(&acts).Error
		uids := make([]int, 0, len(acts))
		for _, a := range acts {
			uids = append(uids, a.UserId)
		}
		userMap := map[int]User{}
		if len(uids) > 0 {
			var users []User
			_ = DB.Unscoped().Select("id, username, email, status, role").Where("id IN ?", uids).Find(&users).Error
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
		cluster := SuspiciousIPCluster{
			IP:           r.IP,
			AccountCount: int(r.AccountCount),
			IsIPBanned:   IsIPBanned(r.IP),
			LastSeenAt:   r.LastSeenAt,
			Accounts:     make([]SuspiciousIPClusterAccount, 0, len(acts)),
		}
		for _, a := range acts {
			u := userMap[a.UserId]
			name := u.Username
			if name == "" {
				name = a.Username
			}
			if u.Status == common.UserStatusBanned || u.Status == common.UserStatusSuspended {
				cluster.HasBanned = true
			}
			cluster.Accounts = append(cluster.Accounts, SuspiciousIPClusterAccount{
				UserId:     a.UserId,
				Username:   name,
				Email:      u.Email,
				Status:     u.Status,
				Role:       u.Role,
				LastSeenAt: a.LastSeenAt,
				SeenCount:  a.SeenCount,
			})
		}
		clusters = append(clusters, cluster)
	}
	return clusters, total, nil
}

func UpdateSuspiciousEventStatus(id int, status string, adminId int) error {
	return DB.Model(&SuspiciousEvent{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status":      status,
		"reviewed_by": adminId,
		"reviewed_at": time.Now().Unix(),
	}).Error
}
