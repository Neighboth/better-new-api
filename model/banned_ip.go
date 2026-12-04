package model

import (
	"errors"
	"net"
	"strings"
	"sync"
	"time"
)

var (
	bannedIPCacheMu      sync.RWMutex
	bannedIPCacheEntries map[string]*BannedIP
	bannedIPCacheExpires time.Time
)

func InvalidateBannedIPCache() {
	bannedIPCacheMu.Lock()
	bannedIPCacheExpires = time.Time{}
	bannedIPCacheEntries = nil
	bannedIPCacheMu.Unlock()
}

// GetBannedIPFast checks the short-lived in-memory banned IP snapshot so global
// HTTP middleware can enforce 403 blocks with near-zero per-request DB load.
func GetBannedIPFast(rawIP string) *BannedIP {
	if DB == nil {
		return nil
	}
	ip := NormalizeBannedIP(rawIP)
	if ip == "" {
		return nil
	}
	now := time.Now()
	bannedIPCacheMu.RLock()
	if bannedIPCacheEntries != nil && now.Before(bannedIPCacheExpires) {
		hit := bannedIPCacheEntries[ip]
		if hit == nil {
			hit = matchBannedCIDR(bannedIPCacheEntries, ip)
		}
		bannedIPCacheMu.RUnlock()
		return hit
	}
	bannedIPCacheMu.RUnlock()

	var all []BannedIP
	if err := DB.Find(&all).Error; err != nil {
		return nil
	}
	next := make(map[string]*BannedIP, len(all))
	for i := range all {
		copyRec := all[i]
		next[NormalizeBannedIP(copyRec.IP)] = &copyRec
	}
	bannedIPCacheMu.Lock()
	bannedIPCacheEntries = next
	bannedIPCacheExpires = now.Add(5 * time.Second)
	bannedIPCacheMu.Unlock()
	if hit := next[ip]; hit != nil {
		return hit
	}
	return matchBannedCIDR(next, ip)
}

func matchBannedCIDR(entries map[string]*BannedIP, ip string) *BannedIP {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return nil
	}
	for key, rec := range entries {
		if !strings.Contains(key, "/") {
			continue
		}
		_, network, err := net.ParseCIDR(key)
		if err == nil && network.Contains(parsed) {
			return rec
		}
	}
	return nil
}

type BannedIP struct {
	Id           int    `json:"id" gorm:"primaryKey;autoIncrement"`
	IP           string `json:"ip" gorm:"type:varchar(64);uniqueIndex;not null"`
	Reason       string `json:"reason" gorm:"type:varchar(512)"`
	BannedBy     int    `json:"banned_by" gorm:"default:0"`
	BannedByName string `json:"banned_by_name" gorm:"type:varchar(64)"`
	CreatedAt    int64  `json:"created_at" gorm:"type:bigint;index"`
}

func NormalizeBannedIP(raw string) string {
	ip := strings.TrimSpace(raw)
	if _, network, err := net.ParseCIDR(ip); err == nil {
		return network.String()
	}
	if parsed := net.ParseIP(ip); parsed != nil {
		return parsed.String()
	}
	return ip
}

func GetBannedIP(rawIP string) (*BannedIP, error) {
	if DB == nil {
		return nil, nil
	}
	ip := NormalizeBannedIP(rawIP)
	if ip == "" {
		return nil, nil
	}
	var rec BannedIP
	if err := DB.Where("ip = ?", ip).First(&rec).Error; err == nil {
		return &rec, nil
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return nil, errors.New("banned IP not found")
	}
	var all []BannedIP
	if err := DB.Where("ip LIKE ?", "%/%").Find(&all).Error; err != nil {
		return nil, err
	}
	for i := range all {
		_, network, err := net.ParseCIDR(all[i].IP)
		if err == nil && network.Contains(parsed) {
			return &all[i], nil
		}
	}
	return nil, errors.New("banned IP not found")
}

func IsIPBanned(rawIP string) bool {
	rec, err := GetBannedIP(rawIP)
	return err == nil && rec != nil && rec.Id > 0
}

func BanIP(rawIP string, reason string, adminId int, adminName string) (*BannedIP, error) {
	ip := NormalizeBannedIP(rawIP)
	if ip == "" {
		return nil, errors.New("invalid IP address")
	}
	if _, _, err := net.ParseCIDR(ip); err != nil && net.ParseIP(ip) == nil {
		return nil, errors.New("invalid IP address or CIDR range")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Blocked by administrator"
	}
	var existing BannedIP
	if err := DB.Where("ip = ?", ip).First(&existing).Error; err == nil && existing.Id > 0 {
		existing.Reason = reason
		existing.BannedBy = adminId
		existing.BannedByName = adminName
		existing.CreatedAt = time.Now().Unix()
		if err := DB.Save(&existing).Error; err != nil {
			return nil, err
		}
		InvalidateBannedIPCache()
		return &existing, nil
	}
	rec := &BannedIP{
		IP:           ip,
		Reason:       reason,
		BannedBy:     adminId,
		BannedByName: adminName,
		CreatedAt:    time.Now().Unix(),
	}
	if err := DB.Create(rec).Error; err != nil {
		return nil, err
	}
	InvalidateBannedIPCache()
	return rec, nil
}

func UnbanIPByID(id int) error {
	if id <= 0 {
		return errors.New("invalid banned IP id")
	}
	res := DB.Where("id = ?", id).Delete(&BannedIP{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("banned IP not found")
	}
	InvalidateBannedIPCache()
	return nil
}

func UnbanIPByAddress(rawIP string) error {
	ip := NormalizeBannedIP(rawIP)
	if ip == "" {
		return errors.New("invalid IP address")
	}
	res := DB.Where("ip = ?", ip).Delete(&BannedIP{})
	if res.Error != nil {
		return res.Error
	}
	InvalidateBannedIPCache()
	return nil
}

func ListBannedIPs(search string, page int, pageSize int) ([]*BannedIP, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := DB.Model(&BannedIP{})
	if s := strings.TrimSpace(search); s != "" {
		like := "%" + s + "%"
		q = q.Where("ip LIKE ? OR reason LIKE ? OR banned_by_name LIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []*BannedIP
	if err := q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}
