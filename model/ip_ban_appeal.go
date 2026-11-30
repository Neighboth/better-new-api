package model

import (
	"errors"
	"strings"
	"time"
)

const (
	IPBanAppealStatusPending  = "pending"
	IPBanAppealStatusApproved = "approved"
	IPBanAppealStatusRejected = "rejected"
)

type IPBanAppeal struct {
	Id             int    `json:"id" gorm:"primaryKey;autoIncrement"`
	IP             string `json:"ip" gorm:"type:varchar(64);index;not null"`
	Email          string `json:"email" gorm:"type:varchar(255);not null"`
	Message        string `json:"message" gorm:"type:text;not null"`
	BanReason      string `json:"ban_reason" gorm:"type:varchar(512)"`
	Status         string `json:"status" gorm:"type:varchar(24);index;not null"`
	ReviewedBy     int    `json:"reviewed_by" gorm:"default:0"`
	ReviewedByName string `json:"reviewed_by_name" gorm:"type:varchar(64)"`
	ReviewedAt     int64  `json:"reviewed_at" gorm:"type:bigint;default:0"`
	CreatedAt      int64  `json:"created_at" gorm:"type:bigint;index"`
}

func (IPBanAppeal) TableName() string {
	return "ip_ban_appeals"
}

// CanSubmitIPBanAppealToday enforces at most 1 appeal per banned IP every 24 hours.
func CanSubmitIPBanAppealToday(rawIP string) (bool, int64, error) {
	if DB == nil {
		return false, 0, errors.New("database not initialized")
	}
	ip := NormalizeBannedIP(rawIP)
	if ip == "" {
		return false, 0, errors.New("invalid IP address")
	}
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	var latest IPBanAppeal
	err := DB.Where("ip = ? AND created_at >= ?", ip, cutoff).Order("created_at DESC").First(&latest).Error
	if err != nil {
		return true, 0, nil
	}
	nextAllowed := latest.CreatedAt + 24*3600
	return false, nextAllowed, nil
}

func CreateIPBanAppeal(rawIP, email, message, banReason string) (*IPBanAppeal, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	ip := NormalizeBannedIP(rawIP)
	email = strings.TrimSpace(email)
	message = strings.TrimSpace(message)
	if ip == "" {
		return nil, errors.New("invalid IP address")
	}
	if email == "" || !strings.Contains(email, "@") || len(email) > 250 {
		return nil, errors.New("please provide a valid email address")
	}
	if len(message) < 5 {
		return nil, errors.New("please provide a brief appeal message")
	}
	if len(message) > 4000 {
		message = message[:4000]
	}
	rec := &IPBanAppeal{
		IP:        ip,
		Email:     email,
		Message:   message,
		BanReason: strings.TrimSpace(banReason),
		Status:    IPBanAppealStatusPending,
		CreatedAt: time.Now().Unix(),
	}
	if err := DB.Create(rec).Error; err != nil {
		return nil, err
	}
	return rec, nil
}

func ListIPBanAppeals(status string, search string, page int, pageSize int) ([]*IPBanAppeal, int64, int64, error) {
	if DB == nil {
		return nil, 0, 0, errors.New("database not initialized")
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	var pendingCount int64
	_ = DB.Model(&IPBanAppeal{}).Where("status = ?", IPBanAppealStatusPending).Count(&pendingCount).Error

	q := DB.Model(&IPBanAppeal{})
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		q = q.Where("status = ?", st)
	}
	if s := strings.TrimSpace(search); s != "" {
		like := "%" + s + "%"
		q = q.Where("ip LIKE ? OR email LIKE ? OR message LIKE ? OR ban_reason LIKE ?", like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pendingCount, err
	}
	var items []*IPBanAppeal
	if err := q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, pendingCount, err
	}
	return items, total, pendingCount, nil
}

func ApproveIPBanAppeal(id int, adminId int, adminName string) (*IPBanAppeal, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	if id <= 0 {
		return nil, errors.New("invalid appeal ID")
	}
	var rec IPBanAppeal
	if err := DB.Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, errors.New("appeal not found")
	}
	_ = UnbanIPByAddress(rec.IP)
	now := time.Now().Unix()
	rec.Status = IPBanAppealStatusApproved
	rec.ReviewedBy = adminId
	rec.ReviewedByName = adminName
	rec.ReviewedAt = now
	if err := DB.Save(&rec).Error; err != nil {
		return nil, err
	}
	// Resolve any other pending appeals for the same IP now that it is unbanned.
	_ = DB.Model(&IPBanAppeal{}).
		Where("ip = ? AND status = ? AND id <> ?", rec.IP, IPBanAppealStatusPending, rec.Id).
		Updates(map[string]any{
			"status":           IPBanAppealStatusApproved,
			"reviewed_by":      adminId,
			"reviewed_by_name": adminName,
			"reviewed_at":      now,
		}).Error
	return &rec, nil
}

func RejectIPBanAppeal(id int, adminId int, adminName string) (*IPBanAppeal, error) {
	if DB == nil {
		return nil, errors.New("database not initialized")
	}
	if id <= 0 {
		return nil, errors.New("invalid appeal ID")
	}
	var rec IPBanAppeal
	if err := DB.Where("id = ?", id).First(&rec).Error; err != nil {
		return nil, errors.New("appeal not found")
	}
	rec.Status = IPBanAppealStatusRejected
	rec.ReviewedBy = adminId
	rec.ReviewedByName = adminName
	rec.ReviewedAt = time.Now().Unix()
	if err := DB.Save(&rec).Error; err != nil {
		return nil, err
	}
	return &rec, nil
}
