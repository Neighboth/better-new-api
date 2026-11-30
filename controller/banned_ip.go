package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetBannedIPs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	items, total, err := model.ListBannedIPs(c.Query("search"), pageInfo.GetPage(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      pageInfo.GetPage(),
			"page_size": pageInfo.GetPageSize(),
		},
	})
}

func AddBannedIP(c *gin.Context) {
	var req struct {
		IP     string `json:"ip"`
		Reason string `json:"reason"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "Invalid request payload")
		return
	}
	if model.NormalizeBannedIP(req.IP) == model.NormalizeBannedIP(c.ClientIP()) {
		common.ApiErrorMsg(c, "You cannot ban your own current IP address")
		return
	}
	rec, err := model.BanIP(req.IP, req.Reason, c.GetInt("id"), c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, rec)
}

func DeleteBannedIP(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "Invalid banned IP ID")
		return
	}
	if err := model.UnbanIPByID(id); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, gin.H{"deleted": true})
}

func SubmitIPBanAppeal(c *gin.Context) {
	clientIP := c.ClientIP()
	ban := model.GetBannedIPFast(clientIP)
	if ban == nil || ban.Id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Your IP address is not currently banned.",
		})
		return
	}
	allowed, nextAllowed, err := model.CanSubmitIPBanAppealToday(ban.IP)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to verify appeal rate limit."})
		return
	}
	if !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success":      false,
			"message":      "You have already submitted an appeal in the last 24 hours. Please wait before submitting another.",
			"next_allowed": nextAllowed,
		})
		return
	}
	var req struct {
		Email   string `json:"email"`
		Message string `json:"message"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid appeal payload."})
		return
	}
	rec, err := model.CreateIPBanAppeal(ban.IP, req.Email, req.Message, ban.Reason)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    rec,
	})
}

func GetIPBanAppeals(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	items, total, pendingCount, err := model.ListIPBanAppeals(
		c.Query("status"),
		c.Query("search"),
		pageInfo.GetPage(),
		pageInfo.GetPageSize(),
	)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":         items,
			"total":         total,
			"pending_count": pendingCount,
			"page":          pageInfo.GetPage(),
			"page_size":     pageInfo.GetPageSize(),
		},
	})
}

func ApproveIPBanAppeal(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "Invalid appeal ID")
		return
	}
	rec, err := model.ApproveIPBanAppeal(id, c.GetInt("id"), c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, rec)
}

func RejectIPBanAppeal(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "Invalid appeal ID")
		return
	}
	rec, err := model.RejectIPBanAppeal(id, c.GetInt("id"), c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, rec)
}

// EnforceBannedIPOnNewUser checks whether a newly registered account originated
// from a banned IP address. If matched, the account is immediately suspended
// indefinitely, a critical suspicious event is logged, and the user receives
// the localized suspension notice email.
func EnforceBannedIPOnNewUser(user *model.User, rawIP string) bool {
	if user == nil || user.Id <= 0 {
		return false
	}
	ban, err := model.GetBannedIP(rawIP)
	if err != nil || ban == nil || ban.Id <= 0 {
		return false
	}
	now := time.Now().Unix()
	reason := fmt.Sprintf("Automatic suspension: account registered from banned IP %s (%s)", ban.IP, ban.Reason)
	updates := map[string]interface{}{
		"status":          common.UserStatusSuspended,
		"suspend_reason":  reason,
		"suspended_until": int64(0), // indefinite
		"suspended_at":    now,
	}
	if dbErr := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; dbErr != nil {
		common.SysError("failed to auto-suspend user from banned IP: " + dbErr.Error())
		return false
	}
	user.Status = common.UserStatusSuspended
	user.SuspendReason = reason
	user.SuspendedUntil = 0
	user.SuspendedAt = now
	_ = model.InvalidateUserCache(user.Id)
	model.RecordLog(user.Id, model.LogTypeManage, reason)
	model.RecordBannedIPRegistrationEvent(user.Id, user.Username, ban.IP, ban.Reason)

	sendGovernanceEmailAsync(user, "user_suspended", map[string]string{
		"reason": reason,
		"until":  "Until further notice",
	})
	return true
}
