package model

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"gorm.io/gorm"
)

type UTMCampaign struct {
	Id           int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UniqueHash   string `json:"-" gorm:"type:varchar(64);uniqueIndex;not null"`
	UtmSource    string `json:"utm_source" gorm:"type:varchar(128);index"`
	UtmMedium    string `json:"utm_medium" gorm:"type:varchar(128);index"`
	UtmCampaign  string `json:"utm_campaign" gorm:"type:varchar(128);index"`
	UtmTerm      string `json:"utm_term" gorm:"type:varchar(128)"`
	UtmContent   string `json:"utm_content" gorm:"type:varchar(128)"`
	Clicks       int64  `json:"clicks" gorm:"type:bigint;default:0;index"`
	FirstClickAt int64  `json:"first_click_at" gorm:"type:bigint;index"`
	LastClickAt  int64  `json:"last_click_at" gorm:"type:bigint;index"`
	CreatedAt    int64  `json:"created_at" gorm:"type:bigint;index"`
}

func cleanUTMParam(v string) string {
	s := strings.TrimSpace(v)
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func computeUTMHash(src, med, camp, term, content string) string {
	sum := sha256.Sum256([]byte(src + "\x00" + med + "\x00" + camp + "\x00" + term + "\x00" + content))
	return hex.EncodeToString(sum[:])
}

func TrackUTMCampaign(src, med, camp, term, content string) (*UTMCampaign, error) {
	src = cleanUTMParam(src)
	med = cleanUTMParam(med)
	camp = cleanUTMParam(camp)
	term = cleanUTMParam(term)
	content = cleanUTMParam(content)
	if src == "" && med == "" && camp == "" && term == "" && content == "" {
		return nil, nil
	}
	hash := computeUTMHash(src, med, camp, term, content)
	now := time.Now().Unix()

	var existing UTMCampaign
	err := DB.Where("unique_hash = ?", hash).First(&existing).Error
	if err == nil && existing.Id > 0 {
		if uErr := DB.Model(&UTMCampaign{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
			"clicks":        gorm.Expr("clicks + 1"),
			"last_click_at": now,
		}).Error; uErr != nil {
			return nil, uErr
		}
		existing.Clicks++
		existing.LastClickAt = now
		return &existing, nil
	}

	row := &UTMCampaign{
		UniqueHash:   hash,
		UtmSource:    src,
		UtmMedium:    med,
		UtmCampaign:  camp,
		UtmTerm:      term,
		UtmContent:   content,
		Clicks:       1,
		FirstClickAt: now,
		LastClickAt:  now,
		CreatedAt:    now,
	}
	if cErr := DB.Create(row).Error; cErr != nil {
		// Handle concurrent creation race by retrying increment
		if uErr := DB.Model(&UTMCampaign{}).Where("unique_hash = ?", hash).Updates(map[string]interface{}{
			"clicks":        gorm.Expr("clicks + 1"),
			"last_click_at": now,
		}).Error; uErr == nil {
			_ = DB.Where("unique_hash = ?", hash).First(row).Error
			return row, nil
		}
		return nil, cErr
	}
	return row, nil
}

func ListUTMCampaigns(search string, page int, pageSize int) ([]*UTMCampaign, int64, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := DB.Model(&UTMCampaign{})
	if s := strings.TrimSpace(search); s != "" {
		like := "%" + s + "%"
		q = q.Where("utm_source LIKE ? OR utm_medium LIKE ? OR utm_campaign LIKE ? OR utm_term LIKE ? OR utm_content LIKE ?", like, like, like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, 0, err
	}
	var totalClicks struct {
		Sum int64
	}
	_ = DB.Model(&UTMCampaign{}).Select("COALESCE(SUM(clicks), 0) AS sum").Scan(&totalClicks).Error

	var items []*UTMCampaign
	if err := q.Order("clicks DESC, last_click_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, 0, err
	}
	return items, total, totalClicks.Sum, nil
}

func DeleteUTMCampaign(id int) error {
	return DB.Delete(&UTMCampaign{}, id).Error
}

func ClearAllUTMCampaigns() error {
	return DB.Where("id > 0").Delete(&UTMCampaign{}).Error
}
