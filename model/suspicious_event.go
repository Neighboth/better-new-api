package model

import (
	"fmt"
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
	EventType        string `json:"event_type" gorm:"type:varchar(48);index"`
	Severity         string `json:"severity" gorm:"type:varchar(16);index"`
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
	Status     int    `json:"status"`
	Role       int    `json:"role"`
	LastSeenAt int64  `json:"last_seen_at"`
	SeenCount  int    `json:"seen_count"`
}

type SuspiciousIPCluster struct {
	IP           string                       `json:"ip"`
	AccountCount int                          `json:"account_count"`
	HasBanned    bool                         `json:"has_banned"`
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

// RecordUserIPAndDetect records a user's IP activity and creates deduplicated
// suspicious events for multi-account IP overlap, banned-IP evasion, and rapid signups.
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
	for _, p := range peers {
		peerIDs = append(peerIDs, p.UserId)
	}
	var peerUsers []User
	_ = DB.Unscoped().Select("id, username, status").Where("id IN ?", peerIDs).Find(&peerUsers).Error

	bannedPeers := make([]string, 0)
	allPeerNames := make([]string, 0, len(peers))
	allPeerIDStrs := make([]string, 0, len(peers))
	seenName := map[int]string{}
	for _, pu := range peerUsers {
		seenName[pu.Id] = pu.Username
		if pu.Status == common.UserStatusBanned || pu.Status == common.UserStatusSuspended {
			bannedPeers = append(bannedPeers, fmt.Sprintf("%s (#%d)", pu.Username, pu.Id))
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

	dedupCutoff := now - 6*3600
	if len(bannedPeers) > 0 {
		recordSuspiciousEventDedup(SuspiciousEvent{
			UserId:           userId,
			Username:         username,
			EventType:        SuspiciousEventBannedIPEvasion,
			Severity:         SuspiciousSeverityCritical,
			IP:               ip,
			RelatedUserIds:   strings.Join(allPeerIDStrs, ","),
			RelatedUsernames: strings.Join(allPeerNames, ", "),
			Details:          fmt.Sprintf("Activity (%s) from IP %s shared with restricted account(s): %s", act, ip, strings.Join(bannedPeers, ", ")),
			Status:           SuspiciousStatusOpen,
			CreatedAt:        now,
		}, dedupCutoff)
	} else {
		recordSuspiciousEventDedup(SuspiciousEvent{
			UserId:           userId,
			Username:         username,
			EventType:        SuspiciousEventMultiAccountIP,
			Severity:         SuspiciousSeverityHigh,
			IP:               ip,
			RelatedUserIds:   strings.Join(allPeerIDStrs, ","),
			RelatedUsernames: strings.Join(allPeerNames, ", "),
			Details:          fmt.Sprintf("Multiple accounts (%d) detected sharing IP %s during %s: %s", len(peers)+1, ip, act, strings.Join(allPeerNames, ", ")),
			Status:           SuspiciousStatusOpen,
			CreatedAt:        now,
		}, dedupCutoff)
	}

	if act == "register" {
		dayCutoff := now - 24*3600
		var recentSignups int64
		_ = DB.Model(&UserIPActivity{}).Where("ip = ? AND action = ? AND first_seen_at >= ?", ip, "register", dayCutoff).Count(&recentSignups).Error
		if recentSignups >= 2 {
			recordSuspiciousEventDedup(SuspiciousEvent{
				UserId:           userId,
				Username:         username,
				EventType:        SuspiciousEventRapidSignupIP,
				Severity:         SuspiciousSeverityHigh,
				IP:               ip,
				RelatedUserIds:   strings.Join(allPeerIDStrs, ","),
				RelatedUsernames: strings.Join(allPeerNames, ", "),
				Details:          fmt.Sprintf("%d accounts registered from IP %s within 24 hours", recentSignups, ip),
				Status:           SuspiciousStatusOpen,
				CreatedAt:        now,
			}, dedupCutoff)
		}
	}
}

func RecordSuspiciousViolationEvent(userId int, username string, rawIP string, details string) {
	if DB == nil || userId <= 0 {
		return
	}
	now := time.Now().Unix()
	recordSuspiciousEventDedup(SuspiciousEvent{
		UserId:    userId,
		Username:  username,
		EventType: SuspiciousEventViolationBurst,
		Severity:  SuspiciousSeverityMedium,
		IP:        normalizeTrackingIP(rawIP),
		Details:   strings.TrimSpace(details),
		Status:    SuspiciousStatusOpen,
		CreatedAt: now,
	}, now-3600)
}

func recordSuspiciousEventDedup(ev SuspiciousEvent, since int64) {
	var count int64
	_ = DB.Model(&SuspiciousEvent{}).
		Where("user_id = ? AND ip = ? AND event_type = ? AND created_at >= ?", ev.UserId, ev.IP, ev.EventType, since).
		Count(&count).Error
	if count > 0 {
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
	OpenCount            int64 `json:"open_count"`
	CriticalCount        int64 `json:"critical_count"`
	MultiAccountIPCount  int64 `json:"multi_account_ip_count"`
	BannedEvasionCount   int64 `json:"banned_evasion_count"`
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
	if err := q.Order("id DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&items).Error; err != nil {
		return nil, 0, SuspiciousEventSummary{}, err
	}

	var summary SuspiciousEventSummary
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ?", SuspiciousStatusOpen).Count(&summary.OpenCount).Error
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ? AND severity = ?", SuspiciousStatusOpen, SuspiciousSeverityCritical).Count(&summary.CriticalCount).Error
	_ = DB.Model(&SuspiciousEvent{}).Where("status = ? AND event_type = ?", SuspiciousStatusOpen, SuspiciousEventBannedIPEvasion).Count(&summary.BannedEvasionCount).Error

	// Count IPs shared by >= 2 distinct accounts (works identically on SQLite, MySQL, PostgreSQL)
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
			_ = DB.Unscoped().Select("id, username, status, role").Where("id IN ?", uids).Find(&users).Error
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
		cluster := SuspiciousIPCluster{
			IP:           r.IP,
			AccountCount: int(r.AccountCount),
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
