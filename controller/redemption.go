package controller

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

// redeemErrorCode maps internal redemption failures to stable response codes.
// Invalid/disabled/expired codes stay collapsed into REDEEM_FAILED. A lifetime
// duplicate and an exhausted distinct-account limit have explicit product errors.
// Balance and amount problems are safe to name because they describe the
// caller's own wallet and never reveal another code's state.
func redeemErrorCode(err error) (string, string) {
	switch {
	case errors.Is(err, model.ErrRedeemLimitReached):
		return "REDEEM_LIMIT_REACHED", "Redemption code usage limit reached"
	case errors.Is(err, model.ErrRedeemAlreadyUsed):
		return "REDEEM_ALREADY_USED", "You have already used this redemption code"
	case errors.Is(err, model.ErrRedeemInvalidAmount):
		return "REDEEM_INVALID_AMOUNT", i18n.MsgRedeemInvalidAmount
	case errors.Is(err, model.ErrRedeemBalanceLimit):
		return "REDEEM_BALANCE_LIMIT", i18n.MsgRedeemBalanceLimit
	default:
		return "REDEEM_FAILED", i18n.MsgRedeemFailed
	}
}

func populateRedemptionsMeta(redemptions []*model.Redemption) {
	if len(redemptions) == 0 {
		return
	}
	userIds := make([]int, 0, len(redemptions))
	usedUserIds := make([]int, 0, len(redemptions))
	for _, r := range redemptions {
		if r.UserId > 0 {
			userIds = append(userIds, r.UserId)
		}
		if r.UsedUserId > 0 {
			usedUserIds = append(usedUserIds, r.UsedUserId)
		}
	}

	resellerUserMap := make(map[int]bool)
	if len(userIds) > 0 {
		var resellerUsers []model.User
		model.DB.Model(&model.User{}).Select("id, role").Where("id IN ? AND role = ?", userIds, common.RoleResellerUser).Find(&resellerUsers)
		for _, u := range resellerUsers {
			resellerUserMap[u.Id] = true
		}
	}

	usernameMap := make(map[int]string)
	if len(usedUserIds) > 0 {
		var usedUsers []model.User
		model.DB.Model(&model.User{}).Select("id, username").Where("id IN ?", usedUserIds).Find(&usedUsers)
		for _, u := range usedUsers {
			usernameMap[u.Id] = u.Username
		}
	}

	for _, r := range redemptions {
		if resellerUserMap[r.UserId] {
			r.IsReseller = true
		}
		if name, ok := usernameMap[r.UsedUserId]; ok {
			r.UsedUsername = name
		}
	}
}

func GetAllRedemptions(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	redemptions, total, err := model.GetAllRedemptions(pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	populateRedemptionsMeta(redemptions)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(redemptions)
	common.ApiSuccess(c, pageInfo)
	return
}

func SearchRedemptions(c *gin.Context) {
	keyword := c.Query("keyword")
	status := c.Query("status")
	pageInfo := common.GetPageQuery(c)
	redemptions, total, err := model.SearchRedemptions(keyword, status, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	populateRedemptionsMeta(redemptions)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(redemptions)
	common.ApiSuccess(c, pageInfo)
	return
}

func GetRedemption(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	redemption, err := model.GetRedemptionById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    redemption,
	})
	return
}

func AddRedemption(c *gin.Context) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		common.ApiErrorI18n(c, i18n.MsgPaymentComplianceRequired)
		return
	}

	redemption := model.Redemption{}
	err := c.ShouldBindJSON(&redemption)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !validateRedemptionAccountLimit(c, redemption.MaxUses) {
		return
	}
	if utf8.RuneCountInString(redemption.Name) == 0 || utf8.RuneCountInString(redemption.Name) > 20 {
		common.ApiErrorI18n(c, i18n.MsgRedemptionNameLength)
		return
	}
	if redemption.Count <= 0 {
		common.ApiErrorI18n(c, i18n.MsgRedemptionCountPositive)
		return
	}
	if redemption.Count > 100 {
		common.ApiErrorI18n(c, i18n.MsgRedemptionCountMax)
		return
	}
	if valid, msg := validateExpiredTime(c, redemption.ExpiredTime); !valid {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": msg})
		return
	}
	modelFilterMode, models, filterErr := normalizeRedemptionModelFilter(redemption.ModelFilterMode, redemption.Models)
	if filterErr != nil {
		common.ApiError(c, filterErr)
		return
	}
	var keys []string
	maxUses := 1
	if redemption.MaxUses != nil {
		maxUses = *redemption.MaxUses
	}
	for i := 0; i < redemption.Count; i++ {
		key := common.GetUUID()
		cleanRedemption := model.Redemption{
			UserId:          c.GetInt("id"),
			Name:            redemption.Name,
			Key:             key,
			CreatedTime:     common.GetTimestamp(),
			Quota:           redemption.Quota,
			Type:            redemption.Type,
			ExpiredTime:     redemption.ExpiredTime,
			ModelFilterMode: modelFilterMode,
			Models:          models,
			MaxUses:         redemption.MaxUses,
		}
		err = cleanRedemption.Insert()
		if err != nil {
			common.SysError("failed to insert redemption: " + err.Error())
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": i18n.T(c, i18n.MsgRedemptionCreateFailed),
				"data":    keys,
			})
			return
		}
		keys = append(keys, key)
	}
	recordManageAudit(c, "redemption.create", map[string]interface{}{
		"name":     redemption.Name,
		"count":    redemption.Count,
		"quota":    logger.LogQuota(redemption.Quota),
		"max_uses": maxUses,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    keys,
	})
	return
}

func normalizeRedemptionModelFilter(mode, modelList string) (string, string, error) {
	mode = strings.TrimSpace(strings.ToLower(mode))
	if mode == "" {
		mode = "none"
	}
	if mode != "none" && mode != "whitelist" && mode != "blacklist" {
		return "", "", errors.New("invalid redemption model filter mode")
	}
	models := make([]string, 0)
	seen := make(map[string]struct{})
	for _, candidate := range strings.Split(modelList, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		models = append(models, candidate)
	}
	if mode == "none" {
		return mode, "", nil
	}
	if len(models) == 0 {
		return "", "", errors.New("model restrictions require at least one model")
	}
	return mode, strings.Join(models, ","), nil
}

func DeleteRedemption(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	err := model.DeleteRedemptionById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func UpdateRedemption(c *gin.Context) {
	statusOnly := c.Query("status_only")
	redemption := model.Redemption{}
	err := c.ShouldBindJSON(&redemption)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !validateRedemptionAccountLimit(c, redemption.MaxUses) {
		return
	}
	cleanRedemption, err := model.GetRedemptionById(redemption.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if statusOnly == "" {
		if valid, msg := validateExpiredTime(c, redemption.ExpiredTime); !valid {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": msg})
			return
		}
		// If you add more fields, please also update redemption.Update()
		cleanRedemption.Name = redemption.Name
		cleanRedemption.Quota = redemption.Quota
		cleanRedemption.ExpiredTime = redemption.ExpiredTime
		if redemption.MaxUses != nil {
			cleanRedemption.MaxUses = redemption.MaxUses
		}
		modelFilterMode, models, filterErr := normalizeRedemptionModelFilter(redemption.ModelFilterMode, redemption.Models)
		if filterErr != nil {
			common.ApiError(c, filterErr)
			return
		}
		cleanRedemption.ModelFilterMode = modelFilterMode
		cleanRedemption.Models = models
	}
	if statusOnly != "" {
		cleanRedemption.Status = redemption.Status
	}
	if statusOnly != "" {
		err = cleanRedemption.UpdateStatus()
	} else {
		err = cleanRedemption.Update()
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "redemption.update", map[string]interface{}{
		"id": cleanRedemption.Id, "max_uses": cleanRedemption.MaxUses,
		"used_count": cleanRedemption.UsedCount, "status": cleanRedemption.Status,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    cleanRedemption,
	})
	return
}

func validateRedemptionAccountLimit(c *gin.Context, limit *int) bool {
	if limit == nil || (*limit >= 0 && *limit <= math.MaxInt32) {
		return true
	}
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"code":    "REDEMPTION_INVALID_LIMIT",
		"message": i18n.T(c, "Distinct-account limit must be an integer between 0 and 2147483647"),
	})
	return false
}

func DeleteInvalidRedemption(c *gin.Context) {
	rows, err := model.DeleteInvalidRedemptions()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    rows,
	})
	return
}

func validateExpiredTime(c *gin.Context, expired int64) (bool, string) {
	if expired != 0 && expired < common.GetTimestamp() {
		return false, i18n.T(c, i18n.MsgRedemptionExpireTimeInvalid)
	}
	return true, ""
}
