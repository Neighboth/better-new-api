package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// WalletHoldEvent records an idempotent SQL wallet adjustment against an open
// operation. Rows are retained so an ambiguous-commit retry cannot charge twice.
type WalletHoldEvent struct {
	HoldID     string `gorm:"type:char(32);primaryKey" json:"hold_id"`
	EventKey   string `gorm:"type:varchar(64);primaryKey" json:"event_key"`
	UserID     int    `gorm:"index;not null" json:"user_id"`
	Delta      int    `json:"delta"`
	TokenID    int    `gorm:"not null;default:0" json:"token_id,omitempty"`
	TokenDelta int    `gorm:"not null;default:0" json:"token_delta,omitempty"`
	CreatedAt  int64  `json:"created_at"`
}

func ApplyWalletHoldDelta(userID int, holdID, eventKey string, delta int) error {
	if userID <= 0 || holdID == "" || len(eventKey) == 0 || len(eventKey) > 64 || int64(delta) > int64(common.MaxWalletQuota) || int64(delta) < -int64(common.MaxWalletQuota) {
		return gorm.ErrInvalidData
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota").Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		var hold WalletTransferHold
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", holdID, userID).First(&hold).Error; err != nil {
			return err
		}
		var previous WalletHoldEvent
		lookup := tx.Where("hold_id = ? AND event_key = ?", holdID, eventKey).Limit(1).Find(&previous)
		if lookup.Error != nil {
			return lookup.Error
		}
		if lookup.RowsAffected > 0 {
			if previous.UserID != userID || previous.Delta != delta || previous.TokenID != 0 || previous.TokenDelta != 0 {
				return ErrWalletHoldConflict
			}
			return nil
		}
		if hold.State != "open" {
			return errors.New("wallet hold is not open")
		}
		balance := int64(user.Quota) + int64(delta)
		if balance < int64(common.MinQuota) || balance > int64(common.MaxWalletQuota) {
			return errors.New("wallet event exceeds supported balance range")
		}
		event := WalletHoldEvent{HoldID: holdID, EventKey: eventKey, UserID: userID, Delta: delta, CreatedAt: time.Now().Unix()}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		if delta != 0 {
			result := tx.Model(&User{}).Where("id = ?", userID).Update("quota", gorm.Expr("quota + ?", delta))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if common.RedisEnabled {
		if err := invalidateUserCache(userID); err != nil {
			common.SysError(fmt.Sprintf("wallet event cache invalidation failed for user %d: %v", userID, err))
		}
	}
	return nil
}

// ReserveWalletHoldQuota combines the SQL balance check, debit and event in one
// transaction. Retrying the same successful reservation does not debit twice.
func ReserveWalletHoldQuota(userID int, holdID, eventKey string, amount int) (bool, error) {
	if userID <= 0 || holdID == "" || len(eventKey) == 0 || len(eventKey) > 64 || amount <= 0 || amount > common.MaxWalletQuota {
		return false, gorm.ErrInvalidData
	}
	reserved := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "quota").Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}
		var hold WalletTransferHold
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ?", holdID, userID).First(&hold).Error; err != nil {
			return err
		}
		var previous WalletHoldEvent
		lookup := tx.Where("hold_id = ? AND event_key = ?", holdID, eventKey).Limit(1).Find(&previous)
		if lookup.Error != nil {
			return lookup.Error
		}
		if lookup.RowsAffected > 0 {
			if previous.UserID != userID || previous.Delta != -amount || previous.TokenID != 0 || previous.TokenDelta != 0 {
				return ErrWalletHoldConflict
			}
			reserved = true
			return nil
		}
		if hold.State != "open" {
			return errors.New("wallet hold is not open")
		}
		if user.Quota < amount {
			return nil
		}
		event := WalletHoldEvent{HoldID: holdID, EventKey: eventKey, UserID: userID, Delta: -amount, CreatedAt: time.Now().Unix()}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		result := tx.Model(&User{}).Where("id = ? AND quota >= ?", userID, amount).Update("quota", gorm.Expr("quota - ?", amount))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("wallet balance changed during reservation")
		}
		reserved = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if reserved && common.RedisEnabled {
		if err := invalidateUserCache(userID); err != nil {
			common.SysError(fmt.Sprintf("wallet reservation cache invalidation failed for user %d: %v", userID, err))
		}
	}
	return reserved, nil
}
