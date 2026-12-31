package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Redemption struct {
	Id              int            `json:"id"`
	UserId          int            `json:"user_id"`
	Key             string         `json:"key" gorm:"type:char(32);uniqueIndex"`
	Status          int            `json:"status" gorm:"default:1"`
	Name            string         `json:"name" gorm:"index"`
	Quota           int            `json:"quota" gorm:"default:100"`
	Type            int            `json:"type" gorm:"type:int;default:0"`                           // 0: Quota, 1: Requests, 2: Tokens
	ModelFilterMode string         `json:"model_filter_mode" gorm:"type:varchar(16);default:'none'"` // none, whitelist, blacklist
	Models          string         `json:"models" gorm:"type:text"`                                  // comma separated models
	CreatedTime     int64          `json:"created_time" gorm:"bigint"`
	RedeemedTime    int64          `json:"redeemed_time" gorm:"bigint"`
	Count           int            `json:"count" gorm:"-:all"` // only for api request
	UsedUserId      int            `json:"used_user_id"`
	MaxUses         *int           `json:"max_uses" gorm:"default:1"`
	UsedCount       int64          `json:"used_count" gorm:"not null;default:0"`
	UsedUsername    string         `json:"used_username" gorm:"-:all"`
	IsReseller      bool           `json:"is_reseller" gorm:"-:all"`
	DeletedAt       gorm.DeletedAt `gorm:"index"`
	ExpiredTime     int64          `json:"expired_time" gorm:"bigint"` // 过期时间，0 表示不过期
}

func GetAllRedemptions(startIdx int, num int) (redemptions []*Redemption, total int64, err error) {
	// 开始事务
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// 获取总数
	err = tx.Model(&Redemption{}).Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// 获取分页数据
	err = tx.Order("id desc").Limit(num).Offset(startIdx).Find(&redemptions).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// 提交事务
	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return redemptions, total, nil
}

func SearchRedemptions(keyword string, status string, startIdx int, num int) (redemptions []*Redemption, total int64, err error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, 0, tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	query := tx.Model(&Redemption{})

	if keyword != "" {
		if id, err := strconv.Atoi(keyword); err == nil {
			query = query.Where("id = ? OR name LIKE ?", id, keyword+"%")
		} else {
			query = query.Where("name LIKE ?", keyword+"%")
		}
	}

	if status != "" {
		now := common.GetTimestamp()
		switch status {
		case "expired":
			query = query.Where(
				"status = ? AND expired_time != 0 AND expired_time < ?",
				common.RedemptionCodeStatusEnabled,
				now,
			)
		case strconv.Itoa(common.RedemptionCodeStatusEnabled):
			query = query.Where(
				"status = ? AND (expired_time = 0 OR expired_time >= ?)",
				common.RedemptionCodeStatusEnabled,
				now,
			)
		case strconv.Itoa(common.RedemptionCodeStatusDisabled):
			query = query.Where("status = ?", common.RedemptionCodeStatusDisabled)
		case strconv.Itoa(common.RedemptionCodeStatusUsed):
			query = query.Where("status = ?", common.RedemptionCodeStatusUsed)
		}
	}

	// Get total count
	err = query.Count(&total).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	// Get paginated data
	err = query.Order("id desc").Limit(num).Offset(startIdx).Find(&redemptions).Error
	if err != nil {
		tx.Rollback()
		return nil, 0, err
	}

	if err = tx.Commit().Error; err != nil {
		return nil, 0, err
	}

	return redemptions, total, nil
}

func GetRedemptionById(id int) (*Redemption, error) {
	if id == 0 {
		return nil, errors.New("id 为空！")
	}
	redemption := Redemption{Id: id}
	var err error = nil
	err = DB.First(&redemption, "id = ?", id).Error
	return &redemption, err
}

func Redeem(key string, userId int) (quota int, err error) {
	quota, _, err = RedeemWithType(key, userId)
	return quota, err
}

// RedeemWithType credits the redemption code and reports which balance it
// credited (0: quota/currency, 1: requests, 2: tokens), so callers can format
// the credited amount without guessing from the quota number.
func RedeemWithType(key string, userId int) (quota int, redemptionType int, err error) {
	if key == "" {
		return 0, 0, errors.New("未提供兑换码")
	}
	if userId <= 0 {
		return 0, 0, errors.New("无效的 user id")
	}
	redemption := &Redemption{}

	keyCol := "`key`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		keyCol = `"key"`
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where(keyCol+" = ?", key).First(redemption).Error
		if err != nil {
			return ErrRedeemKeyInvalid
		}
		var previousUses int64
		if err := tx.Model(&RedemptionUsage{}).Where("redemption_id = ? AND user_id = ?", redemption.Id, userId).Count(&previousUses).Error; err != nil {
			return err
		}
		if previousUses > 0 || redemption.UsedUserId == userId {
			return ErrRedeemAlreadyUsed
		}
		if redemption.Status == common.RedemptionCodeStatusUsed || (redemption.MaxUses != nil && *redemption.MaxUses > 0 && redemption.UsedCount >= int64(*redemption.MaxUses)) {
			return ErrRedeemLimitReached
		}
		if redemption.Status != common.RedemptionCodeStatusEnabled {
			return ErrRedeemKeyUsed
		}
		if redemption.ExpiredTime != 0 && redemption.ExpiredTime < common.GetTimestamp() {
			return ErrRedeemKeyExpired
		}
		if redemption.Quota <= 0 || redemption.Type < 0 || redemption.Type > 2 {
			return ErrRedeemInvalidAmount
		}
		// Only the standard balance type may grow up to the 64-bit wallet
		// ceiling. Request codes stay within the int32 requests column and
		// token codes stay within the 64-bit token balance column.
		maxRedeemAmount := common.MaxWalletQuota
		if redemption.Type == 1 {
			maxRedeemAmount = common.MaxQuota
		}
		if redemption.Quota > maxRedeemAmount {
			return ErrRedeemInvalidAmount
		}
		// CAS serializes claims with edits, soft-deletion, and other claims.
		// The unique ledger below separately enforces the lifetime per-user rule.
		nextStatus := common.RedemptionCodeStatusEnabled
		maxUses := 1
		if redemption.MaxUses != nil {
			maxUses = *redemption.MaxUses
		}
		if maxUses > 0 && redemption.UsedCount+1 >= int64(maxUses) {
			nextStatus = common.RedemptionCodeStatusUsed
		}
		result := tx.Model(&Redemption{}).
			Where("id = ? AND status = ? AND used_count = ? AND used_count < ? AND (max_uses = 0 OR used_count < max_uses)", redemption.Id, common.RedemptionCodeStatusEnabled, redemption.UsedCount, int64(math.MaxInt64)).
			Updates(map[string]interface{}{
				"redeemed_time": common.GetTimestamp(),
				"status":        nextStatus,
				"used_user_id":  userId,
				"used_count":    gorm.Expr("used_count + 1"),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrRedeemLimitReached
		}
		usage := RedemptionUsage{RedemptionID: redemption.Id, UserID: userId, RedeemedAt: common.GetTimestamp()}
		claim := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&usage)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return ErrRedeemAlreadyUsed
		}
		if redemption.ModelFilterMode != "" && redemption.ModelFilterMode != "none" {
			pkg := &UserBalancePackage{
				UserId:          userId,
				RedemptionId:    redemption.Id,
				Name:            redemption.Name,
				Type:            redemption.Type,
				InitialAmount:   int64(redemption.Quota),
				RemainingAmount: int64(redemption.Quota),
				ModelFilterMode: redemption.ModelFilterMode,
				Models:          redemption.Models,
				ExpiredAt:       redemption.ExpiredTime,
				CreatedAt:       common.GetTimestamp(),
				UpdatedAt:       common.GetTimestamp(),
			}
			if err := tx.Create(pkg).Error; err != nil {
				return err
			}
		}

		// Claiming a code without actually crediting an existing user loses
		// transferable value. Guard the SQL addition against overflow and
		// roll back the claim and any restricted package when credit fails.
		column := "quota"
		max := int64(common.MaxWalletQuota)
		switch redemption.Type {
		case 1:
			column = "requests_balance"
			max = int64(common.MaxQuota)
		case 2:
			column = "tokens_balance"
			max = math.MaxInt64
		}
		credit := tx.Model(&User{}).Where("id = ? AND "+column+" <= ?", userId, max-int64(redemption.Quota)).Update(column, gorm.Expr(column+" + ?", redemption.Quota))
		if credit.Error != nil {
			return credit.Error
		}
		if credit.RowsAffected != 1 {
			var count int64
			if countErr := tx.Model(&User{}).Where("id = ?", userId).Count(&count).Error; countErr == nil && count == 0 {
				return gorm.ErrRecordNotFound
			}
			return ErrRedeemBalanceLimit
		}
		return nil
	})
	if err != nil {
		common.SysError("redemption failed: " + err.Error())
		switch {
		case errors.Is(err, ErrRedeemKeyInvalid),
			errors.Is(err, ErrRedeemKeyUsed),
			errors.Is(err, ErrRedeemAlreadyUsed),
			errors.Is(err, ErrRedeemLimitReached),
			errors.Is(err, ErrRedeemKeyExpired),
			errors.Is(err, ErrRedeemInvalidAmount),
			errors.Is(err, ErrRedeemBalanceLimit),
			errors.Is(err, gorm.ErrRecordNotFound):
			return 0, 0, err
		}
		return 0, 0, ErrRedeemFailed
	}
	switch redemption.Type {
	case 1:
		RecordLog(userId, LogTypeTopup, fmt.Sprintf("通过兑换码充值 %d 次请求，兑换码ID %d", redemption.Quota, redemption.Id))
	case 2:
		RecordLog(userId, LogTypeTopup, fmt.Sprintf("通过兑换码充值 %d Tokens，兑换码ID %d", redemption.Quota, redemption.Id))
	default:
		syncCreditUserQuotaCache(userId, redemption.Quota, "redemption")
		RecordLog(userId, LogTypeTopup, fmt.Sprintf("通过兑换码充值 %s，兑换码ID %d", logger.LogQuota(redemption.Quota), redemption.Id))
	}
	return redemption.Quota, redemption.Type, nil
}

type UserBalancePackage struct {
	Id              int    `json:"id" gorm:"primaryKey"`
	UserId          int    `json:"user_id" gorm:"index;not null"`
	RedemptionId    int    `json:"redemption_id" gorm:"index"`
	Name            string `json:"name" gorm:"type:varchar(128)"`
	Type            int    `json:"type" gorm:"default:0"` // 0: Quota, 1: Requests, 2: Tokens
	InitialAmount   int64  `json:"initial_amount" gorm:"bigint"`
	RemainingAmount int64  `json:"remaining_amount" gorm:"bigint"`
	ModelFilterMode string `json:"model_filter_mode" gorm:"type:varchar(16);default:'none'"` // whitelist, blacklist
	Models          string `json:"models" gorm:"type:text"`
	ExpiredAt       int64  `json:"expired_at" gorm:"bigint"` // 0 = never
	CreatedAt       int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt       int64  `json:"updated_at" gorm:"bigint"`
}

func GetUserBalancePackages(userId int) ([]*UserBalancePackage, error) {
	var packages []*UserBalancePackage
	now := common.GetTimestamp()
	err := DB.Where("user_id = ? AND remaining_amount > 0 AND (expired_at = 0 OR expired_at > ?)", userId, now).Order("id asc").Find(&packages).Error
	return packages, err
}

// matchModelName is deliberately strict: a balance package only covers the
// exact model id the administrator wrote. No case folding, wildcard or
// separator normalization - a near miss must never spend a restricted package.
func matchModelName(filterModel, targetModel string) bool {
	f := strings.TrimSpace(filterModel)
	t := strings.TrimSpace(targetModel)
	return f != "" && f == t
}

func DeductUserBalancePackage(userId int, modelName string, poolType int, amount int64, extraModelNames ...string) (deducted int64, err error) {
	if DB == nil {
		return 0, nil
	}
	if amount <= 0 {
		return 0, nil
	}
	if !DB.Migrator().HasTable(&UserBalancePackage{}) {
		return 0, nil
	}
	candidates := append([]string{modelName}, extraModelNames...)
	err = DB.Transaction(func(tx *gorm.DB) error {
		var packages []*UserBalancePackage
		now := common.GetTimestamp()
		if err := lockForUpdate(tx).
			Where("user_id = ? AND type = ? AND remaining_amount > 0 AND (expired_at = 0 OR expired_at > ?)", userId, poolType, now).
			Order("id asc").Find(&packages).Error; err != nil {
			return err
		}

		remaining := amount
		for _, pkg := range packages {
			if !userBalancePackageAllowsModel(pkg, candidates...) {
				continue
			}
			toDeduct := min(remaining, pkg.RemainingAmount)
			result := tx.Model(&UserBalancePackage{}).
				Where("id = ? AND remaining_amount >= ?", pkg.Id, toDeduct).
				Updates(map[string]interface{}{
					"remaining_amount": gorm.Expr("remaining_amount - ?", toDeduct),
					"updated_at":       now,
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				continue
			}
			deducted += toDeduct
			remaining -= toDeduct
			if remaining == 0 {
				break
			}
		}
		return nil
	})
	return deducted, err
}

// UserBalancePackageAvailable returns the portion of an aggregate balance
// that may be spent on modelName. Restricted redemption balances are
// subtracted from the shared balance and added back only when their model
// filter allows this request.
func UserBalancePackageAvailable(userId int, modelName string, poolType int, aggregate int64, extraModelNames ...string) (available int64, restricted bool, err error) {
	if DB == nil {
		return aggregate, false, nil
	}
	if aggregate <= 0 {
		return 0, false, nil
	}
	if !DB.Migrator().HasTable(&UserBalancePackage{}) {
		return aggregate, false, nil
	}
	packages, err := GetUserBalancePackages(userId)
	if err != nil {
		return 0, false, err
	}
	candidates := append([]string{modelName}, extraModelNames...)
	var restrictedTotal int64
	var allowedRestricted int64
	for _, pkg := range packages {
		if pkg.Type != poolType || (pkg.ModelFilterMode != "whitelist" && pkg.ModelFilterMode != "blacklist") {
			continue
		}
		restricted = true
		restrictedTotal += pkg.RemainingAmount
		if userBalancePackageAllowsModel(pkg, candidates...) {
			allowedRestricted += pkg.RemainingAmount
		}
	}
	unrestricted := aggregate - restrictedTotal
	if unrestricted < 0 {
		unrestricted = 0
	}
	return unrestricted + allowedRestricted, restricted, nil
}

func userBalancePackageAllowsModel(pkg *UserBalancePackage, modelNames ...string) bool {
	if pkg.ModelFilterMode != "whitelist" && pkg.ModelFilterMode != "blacklist" {
		return true
	}
	found := false
	filterModels := strings.Split(pkg.Models, ",")
	for _, filterModel := range filterModels {
		for _, m := range modelNames {
			if matchModelName(filterModel, m) {
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	switch pkg.ModelFilterMode {
	case "whitelist":
		return found
	case "blacklist":
		return !found
	default:
		return true
	}
}

func (redemption *Redemption) Insert() error {
	var err error
	err = DB.Create(redemption).Error
	return err
}

func (redemption *Redemption) SelectUpdate() error {
	// This can update zero values
	return DB.Model(redemption).Select("redeemed_time", "status").Updates(redemption).Error
}

// Update Make sure your token's fields is completed, because this will update non-zero values
func (redemption *Redemption) Update() error {
	return redemption.updateWithStatus(false)
}

// UpdateStatus never writes a stale usage counter or last redeemer.
func (redemption *Redemption) UpdateStatus() error { return redemption.updateWithStatus(true) }

func (redemption *Redemption) Delete() error {
	var err error
	err = DB.Delete(redemption).Error
	return err
}

func DeleteRedemptionById(id int) (err error) {
	if id == 0 {
		return errors.New("id 为空！")
	}
	redemption := Redemption{Id: id}
	err = DB.Where(redemption).First(&redemption).Error
	if err != nil {
		return err
	}
	return redemption.Delete()
}

func DeleteInvalidRedemptions() (int64, error) {
	now := common.GetTimestamp()
	result := DB.Where("status IN ? OR (status = ? AND expired_time != 0 AND expired_time < ?)", []int{common.RedemptionCodeStatusUsed, common.RedemptionCodeStatusDisabled}, common.RedemptionCodeStatusEnabled, now).Delete(&Redemption{})
	return result.RowsAffected, result.Error
}
