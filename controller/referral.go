package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func GetReferralSummary(c *gin.Context) {
	ownerID := c.GetInt("id")
	if ownerID <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	var owner model.User
	if err := model.DB.WithContext(c.Request.Context()).Select("id", "inviter_id").First(&owner, ownerID).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	var inviterUsername *string
	if owner.InviterId > 0 {
		var inviter model.User
		err := model.DB.WithContext(c.Request.Context()).Select("username").Where("id = ? AND status = ?", owner.InviterId, common.UserStatusEnabled).First(&inviter).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiError(c, err)
			return
		}
		if err == nil {
			inviterUsername = &inviter.Username
		}
	}
	preview, total, err := model.ListReferralInvitees(c.Request.Context(), ownerID, 1, 20)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	inviterReward, inviteeReward := 0, 0
	if operation_setting.IsPaymentComplianceConfirmed() {
		settings := operation_setting.GetReferralSetting()
		if settings == nil {
			inviterReward, inviteeReward = common.QuotaForInviter, common.QuotaForInvitee
		} else if settings.Enabled {
			inviterReward, inviteeReward = settings.InviterDisplay, settings.InviteeDisplay
		} else {
			inviterReward, inviteeReward = settings.InviterReal, settings.InviteeReal
		}
	}
	common.ApiSuccess(c, gin.H{
		"inviter_username": inviterUsername,
		"inviter_reward":   inviterReward, "invitee_reward": inviteeReward,
		"invitees_preview": preview, "invitees_total": total,
	})
}

func GetReferralInvitees(c *gin.Context) {
	ownerID := c.GetInt("id")
	if ownerID <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	page, pageErr := strconv.Atoi(c.DefaultQuery("p", "1"))
	pageSize, sizeErr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if pageErr != nil || sizeErr != nil || page < 1 || page > 1000000 || pageSize < 1 || pageSize > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid pagination"})
		return
	}
	items, total, err := model.ListReferralInvitees(c.Request.Context(), ownerID, page, pageSize)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}
