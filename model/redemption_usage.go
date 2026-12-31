package model

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RedemptionUsage is intentionally not soft-deleted: a user cannot regain the
// right to redeem by removing history or by increasing a code's account limit.
type RedemptionUsage struct {
	ID           int   `gorm:"primaryKey" json:"id"`
	RedemptionID int   `gorm:"not null;uniqueIndex:idx_redemption_user" json:"redemption_id"`
	UserID       int   `gorm:"not null;uniqueIndex:idx_redemption_user" json:"user_id"`
	RedeemedAt   int64 `json:"redeemed_at"`
}

func (redemption *Redemption) BeforeCreate(tx *gorm.DB) error {
	if redemption.MaxUses == nil {
		one := 1
		redemption.MaxUses = &one
	}
	if *redemption.MaxUses < 0 || *redemption.MaxUses > math.MaxInt32 {
		return errors.New("invalid distinct-account usage limit")
	}
	return nil
}

func (redemption *Redemption) updateWithStatus(statusOnly bool) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var current Redemption
		if err := lockForUpdate(tx).First(&current, redemption.Id).Error; err != nil {
			return err
		}
		fields := map[string]any{}
		maxUses := current.MaxUses
		if !statusOnly {
			if redemption.MaxUses != nil {
				maxUses = redemption.MaxUses
			}
			if maxUses == nil || *maxUses < 0 || *maxUses > math.MaxInt32 {
				return errors.New("invalid distinct-account usage limit")
			}
			fields = map[string]any{"name": redemption.Name, "quota": redemption.Quota, "type": redemption.Type, "expired_time": redemption.ExpiredTime, "model_filter_mode": redemption.ModelFilterMode, "models": redemption.Models, "max_uses": *maxUses}
		}
		status := current.Status
		if statusOnly {
			status = redemption.Status
		}
		if status != common.RedemptionCodeStatusEnabled && status != common.RedemptionCodeStatusDisabled && status != common.RedemptionCodeStatusUsed {
			return errors.New("invalid redemption status")
		}
		if status != common.RedemptionCodeStatusDisabled {
			status = common.RedemptionCodeStatusEnabled
			if maxUses != nil && *maxUses > 0 && current.UsedCount >= int64(*maxUses) {
				status = common.RedemptionCodeStatusUsed
			}
			// An unknown historical claimant cannot be checked against the ledger.
			// Keep that code closed rather than granting an untracked second use.
			if (current.UsedCount > 0 && current.UsedUserId == 0) || (current.Status == common.RedemptionCodeStatusUsed && current.UsedCount == 0) {
				status = common.RedemptionCodeStatusUsed
			}
		}
		fields["status"] = status
		if err := tx.Model(&current).Updates(fields).Error; err != nil {
			return err
		}
		return tx.First(redemption, current.Id).Error
	})
}

// MigrateRedemptionUsages runs after AutoMigrate(Redemption, RedemptionUsage),
// before serving requests. It is idempotent and preserves unknown legacy claims.
func MigrateRedemptionUsages(db *gorm.DB) error {
	if err := db.Unscoped().Model(&Redemption{}).Where("max_uses IS NULL").Update("max_uses", 1).Error; err != nil {
		return err
	}
	var batch []Redemption
	return db.Unscoped().Where("used_count = 0 AND (status = ? OR used_user_id > 0 OR redeemed_time > 0)", common.RedemptionCodeStatusUsed).
		FindInBatches(&batch, 200, func(tx *gorm.DB, _ int) error {
			for _, code := range batch {
				if err := db.Transaction(func(migration *gorm.DB) error {
					if code.UsedUserId > 0 {
						usage := RedemptionUsage{RedemptionID: code.Id, UserID: code.UsedUserId, RedeemedAt: code.RedeemedTime}
						if err := migration.Clauses(clause.OnConflict{DoNothing: true}).Create(&usage).Error; err != nil {
							return err
						}
					}
					return migration.Unscoped().Model(&Redemption{}).Where("id = ? AND used_count = 0", code.Id).Update("used_count", 1).Error
				}); err != nil {
					return err
				}
			}
			return nil
		}).Error
}
