package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

type banOrSuspendRequest struct {
	Reason string `json:"reason"`
	Until  int64  `json:"until"` // unix timestamp (0 = permanent/indefinite)
}

type warnUserRequest struct {
	Reason string `json:"reason"`
}

func formatRestrictionUntil(until int64, permanentLabel string) string {
	if until <= 0 {
		return permanentLabel
	}
	return time.Unix(until, 0).UTC().Format("2006-01-02 15:04 UTC")
}

func sendGovernanceEmailAsync(user *model.User, templateType string, vars map[string]string) {
	if user == nil || strings.TrimSpace(user.Email) == "" {
		return
	}
	email := strings.TrimSpace(user.Email)
	lang := "en"
	if userSetting := user.GetSetting(); strings.TrimSpace(userSetting.Language) != "" {
		lang = userSetting.Language
	}
	baseURL := strings.TrimRight(system_setting.ServerAddress, "/")
	if baseURL == "" {
		baseURL = "/"
	}
	allVars := map[string]string{
		"username":    user.Username,
		"support_url": baseURL + "/tickets",
	}
	for k, v := range vars {
		allVars[k] = v
	}
	go func() {
		subject, body := service.RenderEmail(templateType, lang, allVars)
		if err := common.SendEmailKind(templateType, "", user.Id, subject, email, body); err != nil {
			common.SysError(fmt.Sprintf("failed to send %s email to %s: %v", templateType, email, err))
		}
	}()
}

func loadGovernableTargetUser(c *gin.Context) (*model.User, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return nil, false
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		common.ApiErrorMsg(c, "user not found")
		return nil, false
	}
	if !canManageTargetRole(myRole, user.Role) || user.Role >= common.RoleRootUser {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return nil, false
	}
	return user, true
}

func BanUser(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	var req banOrSuspendRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		common.ApiErrorMsg(c, "Ban reason is required")
		return
	}
	now := time.Now().Unix()
	if req.Until > 0 && req.Until <= now {
		common.ApiErrorMsg(c, "Expiration date must be in the future")
		return
	}
	updates := map[string]interface{}{
		"status":          common.UserStatusBanned,
		"ban_reason":      reason,
		"ban_until":       req.Until,
		"banned_at":       now,
		"suspend_reason":  "",
		"suspended_until": 0,
		"suspended_at":    0,
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.InvalidateUserCache(user.Id)
	model.RecordLog(user.Id, model.LogTypeManage, fmt.Sprintf("Admin banned user (until=%s): %s", formatRestrictionUntil(req.Until, "permanent"), reason))
	sendGovernanceEmailAsync(user, "user_banned", map[string]string{
		"reason": reason,
		"until":  formatRestrictionUntil(req.Until, "Permanent"),
	})
	common.ApiSuccess(c, gin.H{
		"id":         user.Id,
		"status":     common.UserStatusBanned,
		"ban_reason": reason,
		"ban_until":  req.Until,
		"banned_at":  now,
	})
}

func UnbanUser(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	updates := map[string]interface{}{
		"status":     common.UserStatusEnabled,
		"ban_reason": "",
		"ban_until":  0,
		"banned_at":  0,
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.InvalidateUserCache(user.Id)
	model.RecordLog(user.Id, model.LogTypeManage, "Admin lifted user ban")
	common.ApiSuccess(c, gin.H{"id": user.Id, "status": common.UserStatusEnabled})
}

func SuspendUser(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	var req banOrSuspendRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		common.ApiErrorMsg(c, "Suspension reason is required")
		return
	}
	now := time.Now().Unix()
	if req.Until > 0 && req.Until <= now {
		common.ApiErrorMsg(c, "Expiration date must be in the future")
		return
	}
	updates := map[string]interface{}{
		"status":          common.UserStatusSuspended,
		"suspend_reason":  reason,
		"suspended_until": req.Until,
		"suspended_at":    now,
		"ban_reason":      "",
		"ban_until":       0,
		"banned_at":       0,
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.InvalidateUserCache(user.Id)
	model.RecordLog(user.Id, model.LogTypeManage, fmt.Sprintf("Admin suspended user (until=%s): %s", formatRestrictionUntil(req.Until, "indefinite"), reason))
	sendGovernanceEmailAsync(user, "user_suspended", map[string]string{
		"reason": reason,
		"until":  formatRestrictionUntil(req.Until, "Until further notice"),
	})
	common.ApiSuccess(c, gin.H{
		"id":              user.Id,
		"status":          common.UserStatusSuspended,
		"suspend_reason":  reason,
		"suspended_until": req.Until,
		"suspended_at":    now,
	})
}

func UnsuspendUser(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	updates := map[string]interface{}{
		"status":          common.UserStatusEnabled,
		"suspend_reason":  "",
		"suspended_until": 0,
		"suspended_at":    0,
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	_ = model.InvalidateUserCache(user.Id)
	model.RecordLog(user.Id, model.LogTypeManage, "Admin lifted user suspension")
	common.ApiSuccess(c, gin.H{"id": user.Id, "status": common.UserStatusEnabled})
}

func WarnUser(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	var req warnUserRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		common.ApiErrorMsg(c, "Warning reason is required")
		return
	}
	adminId := c.GetInt("id")
	adminName := c.GetString("username")
	warning, totalWarnings, err := model.CreateUserWarning(user.Id, adminId, adminName, reason)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if totalWarnings >= 2 {
		go model.RecordSuspiciousViolationEvent(user.Id, user.Username, c.ClientIP(), fmt.Sprintf("User accumulated %d official warnings (latest: %s)", totalWarnings, reason))
	}
	model.RecordLog(user.Id, model.LogTypeManage, fmt.Sprintf("Admin sent official warning (#%d): %s", totalWarnings, reason))
	sendGovernanceEmailAsync(user, "user_warning", map[string]string{
		"reason":        reason,
		"warning_count": strconv.Itoa(totalWarnings),
	})
	common.ApiSuccess(c, gin.H{
		"warning":       warning,
		"warning_count": totalWarnings,
	})
}

func GetUserWarnings(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	items, total, err := model.ListUserWarnings(user.Id, pageInfo.GetPage(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}

func DeleteUserWarning(c *gin.Context) {
	user, ok := loadGovernableTargetUser(c)
	if !ok {
		return
	}
	warningId, err := strconv.Atoi(c.Param("warning_id"))
	if err != nil || warningId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	remaining, err := model.DeleteUserWarning(user.Id, warningId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordLog(user.Id, model.LogTypeManage, fmt.Sprintf("Admin deleted user warning #%d", warningId))
	common.ApiSuccess(c, gin.H{"id": warningId, "warning_count": remaining})
}

func GetSelfWarnings(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		common.ApiErrorMsg(c, "authentication required")
		return
	}
	pageInfo := common.GetPageQuery(c)
	items, total, err := model.ListUserWarnings(userId, pageInfo.GetPage(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pending, _ := model.ListUnacknowledgedUserWarnings(userId)
	if items == nil {
		items = []*model.UserWarning{}
	}
	if pending == nil {
		pending = []*model.UserWarning{}
	}
	common.ApiSuccess(c, gin.H{
		"items":                items,
		"total":                total,
		"page":                 pageInfo.GetPage(),
		"page_size":            pageInfo.GetPageSize(),
		"unacknowledged_count": len(pending),
		"pending_warnings":     pending,
	})
}

func AcknowledgeSelfWarning(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		common.ApiErrorMsg(c, "authentication required")
		return
	}
	warningId, err := strconv.Atoi(c.Param("id"))
	if err != nil || warningId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	updated, err := model.AcknowledgeUserWarning(userId, warningId)
	if err != nil {
		common.ApiErrorMsg(c, "Warning not found")
		return
	}
	common.ApiSuccess(c, updated)
}

func GetSuspiciousEvents(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	items, total, summary, err := model.ListSuspiciousEvents(model.SuspiciousEventFilter{
		EventType: c.Query("event_type"),
		Severity:  c.Query("severity"),
		Status:    c.Query("status"),
		Search:    c.Query("search"),
		IP:        c.Query("ip"),
		Page:      pageInfo.GetPage(),
		PageSize:  pageInfo.GetPageSize(),
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      pageInfo.GetPage(),
			"page_size": pageInfo.GetPageSize(),
			"summary":   summary,
		},
	})
}

func GetSuspiciousIPClusters(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	clusters, total, err := model.ListSuspiciousIPClusters(c.Query("search"), pageInfo.GetPage(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"items":     clusters,
			"total":     total,
			"page":      pageInfo.GetPage(),
			"page_size": pageInfo.GetPageSize(),
		},
	})
}

type suspiciousClusterActionRequest struct {
	ClusterKey    string `json:"cluster_key"`
	Action        string `json:"action"`
	Reason        string `json:"reason"`
	SuspendReason string `json:"suspend_reason"`
	UserIDs       []int  `json:"user_ids"`
	LastSeenAt    int64  `json:"last_seen_at"`
}

// ApplySuspiciousClusterAction implements the two bulk decisions on the
// multi-account IP cluster page: ignore, or quick-response (suspend every
// account except the most recently used one and warn that last account).
// Email delivery stays enabled for every affected user.
func ApplySuspiciousClusterAction(c *gin.Context) {
	var req suspiciousClusterActionRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	action := strings.TrimSpace(strings.ToLower(req.Action))
	if action != "ignore" && action != "quick_action" {
		common.ApiErrorMsg(c, "invalid cluster action")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		common.ApiErrorMsg(c, "Reason is required")
		return
	}
	key := strings.TrimSpace(req.ClusterKey)
	if key == "" {
		common.ApiErrorMsg(c, "Missing cluster key")
		return
	}

	result := gin.H{
		"cluster_key": key,
		"action":      action,
		"suspended":   0,
		"warned":      0,
		"skipped":     0,
	}

	allowedUserID := 0
	restrictedUserIDs := make([]int, 0)
	if action == "quick_action" {
		if len(req.UserIDs) < 2 {
			common.ApiErrorMsg(c, "The cluster must contain at least two accounts")
			return
		}
		type candidate struct {
			user *model.User
			seen int64
		}
		candidates := make([]candidate, 0, len(req.UserIDs))
		for _, uid := range req.UserIDs {
			if uid <= 0 {
				continue
			}
			user, err := model.GetUserById(uid, false)
			if err != nil || user == nil {
				continue
			}
			if user.Role >= common.RoleAdminUser {
				result["skipped"] = result["skipped"].(int) + 1
				continue
			}
			var lastSeen int64
			_ = model.DB.Model(&model.UserIPActivity{}).
				Where("user_id = ?", uid).
				Select("COALESCE(MAX(last_seen_at), 0)").
				Scan(&lastSeen).Error
			candidates = append(candidates, candidate{user: user, seen: lastSeen})
		}
		if len(candidates) < 2 {
			common.ApiErrorMsg(c, "No manageable accounts remain in this cluster")
			return
		}
		// The most recently active account gets the warning, not a suspension.
		latest := 0
		for i := 1; i < len(candidates); i++ {
			if candidates[i].seen > candidates[latest].seen {
				latest = i
			}
		}
		suspendReason := strings.TrimSpace(req.SuspendReason)
		if suspendReason == "" {
			suspendReason = reason
		}
		now := time.Now().Unix()
		adminID := c.GetInt("id")
		adminName := c.GetString("username")
		for i, candidate := range candidates {
			user := candidate.user
			if i == latest {
				allowedUserID = user.Id
				warning, totalWarnings, err := model.CreateUserWarning(user.Id, adminID, adminName, reason)
				if err == nil {
					model.RecordLog(user.Id, model.LogTypeManage, fmt.Sprintf("Cluster quick response warning (#%d): %s", totalWarnings, reason))
					sendGovernanceEmailAsync(user, "user_warning", map[string]string{
						"reason":        reason,
						"warning_count": strconv.Itoa(totalWarnings),
					})
					_ = warning
					result["warned"] = result["warned"].(int) + 1
				} else {
					result["skipped"] = result["skipped"].(int) + 1
				}
				continue
			}
			updates := map[string]interface{}{
				"status":          common.UserStatusSuspended,
				"suspend_reason":  suspendReason,
				"suspended_until": 0,
				"suspended_at":    now,
				"ban_reason":      "",
				"ban_until":       0,
				"banned_at":       0,
			}
			if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
				result["skipped"] = result["skipped"].(int) + 1
				continue
			}
			_ = model.InvalidateUserCache(user.Id)
			model.RecordLog(user.Id, model.LogTypeManage, "Cluster quick response: suspended indefinitely: "+suspendReason)
			sendGovernanceEmailAsync(user, "user_suspended", map[string]string{
				"reason": suspendReason,
				"until":  formatRestrictionUntil(0, "Until further notice"),
			})
			result["suspended"] = result["suspended"].(int) + 1
			restrictedUserIDs = append(restrictedUserIDs, user.Id)
		}
	}

	if err := model.RecordSuspiciousClusterDecision(key, action, reason, req.LastSeenAt, allowedUserID, restrictedUserIDs); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func UpdateSuspiciousEventStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid event id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	st := strings.TrimSpace(strings.ToLower(req.Status))
	if st != model.SuspiciousStatusOpen && st != model.SuspiciousStatusReviewed && st != model.SuspiciousStatusDismissed {
		common.ApiErrorMsg(c, "invalid status")
		return
	}
	if err := model.UpdateSuspiciousEventStatus(id, st, c.GetInt("id")); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"id": id, "status": st})
}
