/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"gorm.io/gorm"
)

type CryptoDeposit struct {
	Id            int     `json:"id" gorm:"primaryKey;autoIncrement"`
	GuestKey      string  `json:"-" gorm:"size:64;index"`
	UserId        int     `json:"user_id" gorm:"index"`
	Username      string  `json:"username" gorm:"type:varchar(100);index"`
	Network       string  `json:"network" gorm:"type:varchar(50);index"`
	Address       string  `json:"address" gorm:"type:varchar(255)"`
	Amount        float64 `json:"amount"` // USD money amount
	AmountUSD     string  `json:"amount_usd" gorm:"type:varchar(40);not null;default:''"`
	Quota         int64   `json:"quota"` // Quota to add; zero for model donations
	Purpose       string  `json:"purpose" gorm:"type:varchar(24);not null;default:'wallet_topup';index"`
	ModelID       int     `json:"model_id" gorm:"index;default:0"`
	ReferenceCode string  `json:"reference_code" gorm:"unique;type:varchar(64);index"`
	TradeNo       string  `json:"trade_no" gorm:"unique;type:varchar(100);index"`
	TxHash        string  `json:"tx_hash" gorm:"type:varchar(255);index"`
	// Nullable unique claim: multiple unsubmitted or rejected notices are
	// allowed, but two pending/approved notices cannot claim one transfer.
	TxClaim       *string `json:"-" gorm:"size:64;uniqueIndex"`
	SenderAddress string  `json:"sender_address" gorm:"type:varchar(255)"`
	Status        string  `json:"status" gorm:"type:varchar(20);index;default:'pending'"` // pending, approved, rejected
	RejectReason  string  `json:"reject_reason" gorm:"type:text"`
	CreateTime    int64   `json:"create_time"`
	CompleteTime  int64   `json:"complete_time"`
}

const (
	CryptoDepositStatusPending  = "pending"
	CryptoDepositStatusApproved = "approved"
	CryptoDepositStatusRejected = "rejected"
)

func GenerateCryptoReferenceCode() string {
	bytes := make([]byte, 4)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("CR-%d", time.Now().Unix()%1000000)
	}
	return fmt.Sprintf("CR-%s", strings.ToUpper(hex.EncodeToString(bytes)))
}

func (deposit *CryptoDeposit) Insert() error {
	var err error
	err = DB.Create(deposit).Error
	return err
}

func CreateCryptoDeposit(deposit *CryptoDeposit) error {
	if deposit.UserId <= 0 {
		return errors.New("invalid user id")
	}
	if deposit.ReferenceCode == "" {
		deposit.ReferenceCode = GenerateCryptoReferenceCode()
	}
	if deposit.TradeNo == "" {
		deposit.TradeNo = fmt.Sprintf("CRYPTO-USR%d-%s-%d", deposit.UserId, common.GetRandomString(6), time.Now().Unix())
	}
	deposit.Status = CryptoDepositStatusPending
	deposit.CreateTime = time.Now().Unix()
	return deposit.Insert()
}

func SubmitCryptoTxHash(userId int, depositId int, txHash string, senderAddress string, guestKeys ...string) (*CryptoDeposit, error) {
	txHash = strings.TrimSpace(txHash)
	senderAddress = strings.TrimSpace(senderAddress)
	if txHash == "" {
		return nil, errors.New("İşlem Özeti (TxID / Hash) boş bırakılamaz")
	}

	if len(txHash) > 255 || len(senderAddress) > 255 || userId < 0 || (userId == 0 && (len(guestKeys) != 1 || len(guestKeys[0]) != 64)) || depositId <= 0 {
		return nil, ErrPaymentConflict
	}
	deposit := &CryptoDeposit{}
	err := DB.Transaction(func(tx *gorm.DB) error {
		query := lockForUpdate(tx).Where("id = ? AND user_id = ?", depositId, userId)
		if userId == 0 {
			query = query.Where("guest_key = ? AND purpose = ?", guestKeys[0], PaymentPurposeDonation)
		}
		if err := query.First(deposit).Error; err != nil {
			return errors.New("ödeme kaydı bulunamadı")
		}
		if deposit.Status != CryptoDepositStatusPending {
			return errors.New("bu ödeme talebi zaten sonuçlandırılmış")
		}
		if deposit.TxHash != "" {
			if deposit.TxHash == txHash && deposit.SenderAddress == senderAddress {
				return nil // Acknowledgement lost; the original notice is immutable.
			}
			return ErrPaymentConflict
		}
		// Older transfers predate tx_claim. Keep checking them without changing
		// historical accounting or requiring a destructive deduplication migration.
		var duplicates int64
		if err := tx.Model(&CryptoDeposit{}).Where("tx_hash = ? AND status <> ?", txHash, CryptoDepositStatusRejected).Count(&duplicates).Error; err != nil {
			return ErrPaymentConflict
		}
		if duplicates != 0 {
			return errors.New("bu TxID / İşlem Özeti zaten başka bir ödemede kullanılmış veya onay bekliyor")
		}
		claim := common.Sha256([]byte(txHash))
		result := tx.Model(deposit).Where("user_id = ? AND status = ? AND tx_claim IS NULL", userId, CryptoDepositStatusPending).
			Updates(map[string]any{"tx_hash": txHash, "tx_claim": claim, "sender_address": senderAddress})
		if result.Error != nil || result.RowsAffected != 1 {
			return ErrPaymentConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deposit, nil
}

func GetUserCryptoDeposits(userId int, offset int, limit int, purpose string) ([]*CryptoDeposit, int64, error) {
	var deposits []*CryptoDeposit
	var total int64
	countQuery := DB.Model(&CryptoDeposit{}).Where("user_id = ?", userId)
	listQuery := DB.Where("user_id = ?", userId)
	if purpose == PaymentPurposeDonation || purpose == PaymentPurposeWallet {
		countQuery = countQuery.Where("purpose = ?", purpose)
		listQuery = listQuery.Where("purpose = ?", purpose)
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := listQuery.
		Order("id desc").
		Offset(offset).
		Limit(limit).
		Find(&deposits).Error
	return deposits, total, err
}

func GetAdminCryptoDeposits(status string, keyword string, offset int, limit int) ([]*CryptoDeposit, int64, error) {
	var deposits []*CryptoDeposit
	var total int64
	query := DB.Model(&CryptoDeposit{})

	status = strings.TrimSpace(status)
	if status != "" && status != "all" {
		query = query.Where("status = ?", status)
	}

	keyword = strings.TrimSpace(keyword)
	if keyword != "" {
		query = query.Where("username LIKE ? OR reference_code LIKE ? OR tx_hash LIKE ? OR sender_address LIKE ?",
			"%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Order("id desc").
		Offset(offset).
		Limit(limit).
		Find(&deposits).Error
	return deposits, total, err
}

func ApproveCryptoDeposit(depositId int, adminUsername string, callerIp string) (*CryptoDeposit, error) {
	var purpose string
	if err := DB.Model(&CryptoDeposit{}).Where("id = ?", depositId).Select("purpose").Scan(&purpose).Error; err != nil {
		return nil, err
	}
	if purpose == PaymentPurposeDonation {
		return ApproveCryptoDonationDeposit(depositId, adminUsername, callerIp)
	}

	deposit := &CryptoDeposit{}
	var quotaToAdd int

	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", depositId).First(deposit).Error; err != nil {
			return errors.New("kripto ödeme kaydı bulunamadı")
		}

		if deposit.Status != CryptoDepositStatusPending {
			return errors.New("bu ödeme zaten sonuçlandırılmış")
		}

		if deposit.Purpose != PaymentPurposeWallet || deposit.ModelID != 0 || strings.TrimSpace(deposit.TxHash) == "" {
			return ErrPaymentMethodMismatch
		}
		if deposit.Quota <= 0 || deposit.Quota > math.MaxInt32 {
			return errors.New("invalid quota amount")
		}

		quotaToAdd = int(deposit.Quota)
		deposit.Status = CryptoDepositStatusApproved
		deposit.CompleteTime = time.Now().Unix()

		if err := tx.Save(deposit).Error; err != nil {
			return err
		}

		// Also record TopUp row for unified billing history
		topUp := &TopUp{
			UserId:          deposit.UserId,
			Amount:          int64(deposit.Amount),
			Money:           deposit.Amount,
			TradeNo:         deposit.TradeNo,
			PaymentMethod:   PaymentMethodCrypto,
			PaymentProvider: PaymentProviderCrypto,
			CreateTime:      deposit.CreateTime,
			CompleteTime:    deposit.CompleteTime,
			Status:          common.TopUpStatusSuccess,
		}
		if err := tx.Create(topUp).Error; err != nil {
			return err
		}

		return creditTopUpQuota(tx, deposit.UserId, quotaToAdd, nil)
	})

	if err != nil {
		return nil, err
	}

	syncCreditUserQuotaCache(deposit.UserId, quotaToAdd, "crypto topup")
	RecordTopupLog(
		deposit.UserId,
		fmt.Sprintf("Kripto (%s) ödemesi onaylandı. Tutar: $%.2f, Bakiye: %s, TxID: %s, Referans: %s (Onaylayan: %s)",
			deposit.Network, deposit.Amount, logger.LogQuota(quotaToAdd), deposit.TxHash, deposit.ReferenceCode, adminUsername),
		callerIp,
		PaymentMethodCrypto,
		PaymentProviderCrypto,
	)

	return deposit, nil
}

func RejectCryptoDeposit(depositId int, reason string) (*CryptoDeposit, error) {
	deposit := &CryptoDeposit{}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", depositId).First(deposit).Error; err != nil {
			return errors.New("crypto deposit not found")
		}
		if deposit.Status != CryptoDepositStatusPending {
			return errors.New("this deposit has already been finalized")
		}
		deposit.Status = CryptoDepositStatusRejected
		deposit.TxClaim = nil
		deposit.RejectReason = strings.TrimSpace(reason)
		deposit.CompleteTime = time.Now().Unix()
		if err := tx.Save(deposit).Error; err != nil {
			return err
		}
		if deposit.Purpose == PaymentPurposeDonation {
			order, err := lockCryptoDonationOrderTx(tx, deposit)
			if err != nil {
				return err
			}
			result := tx.Model(order).Where("status = ? AND revision = ?", "pending", order.Revision).
				Updates(map[string]any{"status": "cancelled", "revision": order.Revision + 1, "updated_at": deposit.CompleteTime})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrPaymentConflict
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deposit, nil
}
