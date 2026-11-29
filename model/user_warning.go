package model

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type UserWarning struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId    int    `json:"user_id" gorm:"index;not null"`
	AdminId   int    `json:"admin_id" gorm:"index"`
	AdminName string `json:"admin_name" gorm:"type:varchar(64)"`
	Reason    string `json:"reason" gorm:"type:text;not null"`
	CreatedAt int64  `json:"created_at" gorm:"type:bigint;index"`
}

func InvalidateUserCache(userId int) error {
	return invalidateUserCache(userId)
}

func CreateUserWarning(userId int, adminId int, adminName string, reason string) (*UserWarning, int, error) {
	w := &UserWarning{
		UserId:    userId,
		AdminId:   adminId,
		AdminName: strings.TrimSpace(adminName),
		Reason:    strings.TrimSpace(reason),
		CreatedAt: time.Now().Unix(),
	}
	if err := DB.Create(w).Error; err != nil {
		return nil, 0, err
	}
	var count int64
	_ = DB.Model(&UserWarning{}).Where("user_id = ?", userId).Count(&count).Error
	_ = DB.Model(&User{}).Where("id = ?", userId).Update("warning_count", int(count)).Error
	invalidateUserCache(userId)
	return w, int(count), nil
}

func ListUserWarnings(userId int, page int, pageSize int) ([]*UserWarning, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	var total int64
	q := DB.Model(&UserWarning{}).Where("user_id = ?", userId)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []*UserWarning
	err := q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

// ResolveExpiredRestriction automatically restores a banned or suspended user
// back to enabled once their configured BanUntil or SuspendedUntil timestamp passes.
func ResolveExpiredRestriction(user *User) bool {
	if user == nil || user.Id <= 0 || DB == nil {
		return false
	}
	now := time.Now().Unix()
	if user.Status == common.UserStatusBanned && user.BanUntil > 0 && user.BanUntil <= now {
		updates := map[string]interface{}{
			"status":     common.UserStatusEnabled,
			"ban_reason": "",
			"ban_until":  0,
			"banned_at":  0,
		}
		if err := DB.Model(&User{}).Where("id = ?", user.Id).Updates(updates).Error; err == nil {
			user.Status = common.UserStatusEnabled
			user.BanReason = ""
			user.BanUntil = 0
			user.BannedAt = 0
			invalidateUserCache(user.Id)
			return true
		}
	}
	if user.Status == common.UserStatusSuspended && user.SuspendedUntil > 0 && user.SuspendedUntil <= now {
		updates := map[string]interface{}{
			"status":          common.UserStatusEnabled,
			"suspend_reason":  "",
			"suspended_until": 0,
			"suspended_at":    0,
		}
		if err := DB.Model(&User{}).Where("id = ?", user.Id).Updates(updates).Error; err == nil {
			user.Status = common.UserStatusEnabled
			user.SuspendReason = ""
			user.SuspendedUntil = 0
			user.SuspendedAt = 0
			invalidateUserCache(user.Id)
			return true
		}
	}
	return false
}
