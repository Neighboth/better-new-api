package controller

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// DownloadUserArchive releases only completed private archives. Unlike ordinary
// account management, even root may not export an equal-role account.
func DownloadUserArchive(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("X-Content-Type-Options", "nosniff")
	id, err := strconv.Atoi(c.Param("id"))
	formats, ok := c.Request.URL.Query()["format"]
	if err != nil || id <= 0 || !ok || len(formats) != 1 || (formats[0] != "zip" && formats[0] != "tar" && formats[0] != "tar.gz") {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "USER_ARCHIVE_INVALID", "message": common.TranslateMessage(c, i18n.MsgInvalidParams)})
		return
	}
	user, err := model.GetUserProfileForAdmin(id)
	if err != nil {
		status, key := http.StatusInternalServerError, i18n.MsgDatabaseError
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status, key = http.StatusNotFound, i18n.MsgNotFound
		}
		c.JSON(status, gin.H{"success": false, "code": "USER_ARCHIVE_UNAVAILABLE", "message": common.TranslateMessage(c, key)})
		return
	}
	if c.GetInt("role") <= user.Role || !authz.Can(c.GetInt("id"), c.GetInt("role"), authz.UserRead) || !authz.Can(c.GetInt("id"), c.GetInt("role"), authz.LogRead) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "code": "USER_ARCHIVE_FORBIDDEN", "message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege)})
		return
	}
	archive, err := service.BuildUserArchive(c.Request.Context(), id, formats[0])
	if err != nil {
		status, code, key := http.StatusInternalServerError, "USER_ARCHIVE_FAILED", i18n.MsgGenerateFailed
		switch {
		case errors.Is(err, service.ErrUserArchiveBusy):
			status, code, key = http.StatusTooManyRequests, "USER_ARCHIVE_BUSY", i18n.MsgRetryLater
		case errors.Is(err, service.ErrUserArchiveLimit):
			status, code = http.StatusRequestEntityTooLarge, "USER_ARCHIVE_LIMIT"
		case errors.Is(err, context.DeadlineExceeded):
			status, code = http.StatusGatewayTimeout, "USER_ARCHIVE_TIMEOUT"
		case errors.Is(err, context.Canceled):
			status, code = http.StatusRequestTimeout, "USER_ARCHIVE_CANCELED"
		}
		// Storage/SQL errors may contain credentials or private paths.
		c.JSON(status, gin.H{"success": false, "code": code, "message": common.TranslateMessage(c, key)})
		return
	}
	defer func() {
		if archive.Close() != nil {
			common.SysError("user archive private-file cleanup failed")
		}
	}()
	file, err := os.Open(archive.Path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "USER_ARCHIVE_FAILED", "message": common.TranslateMessage(c, i18n.MsgGenerateFailed)})
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "USER_ARCHIVE_FAILED", "message": common.TranslateMessage(c, i18n.MsgGenerateFailed)})
		return
	}
	if c.Request.Context().Err() != nil {
		return
	}
	// Audit release before writing bytes: a disconnected client may still have
	// received sensitive data. This event does not claim delivery completed.
	params := map[string]interface{}{"id": id, "target_user_id": id, "format": formats[0], "bytes": info.Size()}
	if err := model.RecordOperationAuditLog(c.GetInt("id"), auditContentEN("user.archive_download", params), common.RealClientIP(c), "user.archive_download", params, auditOperatorInfo(c), nil); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "USER_ARCHIVE_FAILED", "message": common.TranslateMessage(c, i18n.MsgGenerateFailed)})
		return
	}
	markAuditLogged(c)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archive.Filename}))
	c.Header("Content-Type", archive.ContentType)
	c.Header("Content-Length", strconv.FormatInt(info.Size(), 10))
	c.Status(http.StatusOK)
	if _, err := io.CopyN(c.Writer, file, info.Size()); err != nil {
		common.SysError("user archive download interrupted")
	}
}

// GetUserDetail aggregates everything an administrator may need to know about
// one account in a single request: the profile (without secrets), the recent
// usage logs, the live dashboard sessions, the 2FA state, the OAuth bindings,
// the subscriptions and the ticket count. The route is admin-only and sits
// behind the user:read permission; it exists so the user detail page does not
// fan out into a dozen separate requests.
func GetUserDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserProfileForAdmin(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	user.AdminPermissions = authz.Capabilities(user.Id, user.Role)

	now := common.GetTimestamp()

	// Recent usage logs (latest 12). A failure here must not hide the rest
	// of the profile.
	recentLogs, logsTotal, logsErr := model.GetUserLogs(id, 0, 0, 0, "", "", 0, 12, "", "", "")
	if logsErr != nil {
		recentLogs = []*model.Log{}
		logsTotal = 0
	}

	sessions, sessionsErr := model.ListActiveUserSessions(id, "", now)
	if sessionsErr != nil {
		sessions = []model.UserSession{}
	}
	sessionsCount := int64(len(sessions))

	twoFAEnabled, twoFAErr := model.IsTwoFAEnabled(id)
	if twoFAErr != nil {
		twoFAEnabled = false
	}

	bindings, bindingsErr := model.GetUserOAuthBindingsByUserId(id)
	if bindingsErr != nil {
		bindings = nil
	}

	subscriptions, subsErr := model.GetAllUserSubscriptions(id)
	if subsErr != nil {
		subscriptions = []model.SubscriptionSummary{}
	}

	_, ticketsTotal, ticketsErr := model.GetUserTickets(id, 1, 1, "", "")
	if ticketsErr != nil {
		ticketsTotal = 0
	}

	ftJobs, ftErr := model.ListUserFineTuningJobs(id, 100)
	if ftErr != nil {
		ftJobs = []model.FineTuningJob{}
	} else {
		populateFineTuningFileFlags(ftJobs)
	}

	warnings, warningsTotal, warnErr := model.ListUserWarnings(id, 1, 20)
	if warnErr != nil {
		warnings = []*model.UserWarning{}
		warningsTotal = 0
	}

	rateLimitStatus := middleware.GetUserRateLimitStatus(user.Id, user.Group)
	lastKnownIP, _ := model.GetLastKnownUserIP(id)

	common.ApiSuccess(c, gin.H{
		"user":                  user,
		"last_known_ip":         lastKnownIP,
		"recent_logs":           recentLogs,
		"recent_logs_total":     logsTotal,
		"active_sessions":       sessions,
		"active_sessions_count": sessionsCount,
		"two_fa_enabled":        twoFAEnabled,
		"oauth_bindings":        bindings,
		"subscriptions":         subscriptions,
		"tickets_count":         ticketsTotal,
		"fine_tuning_jobs":      ftJobs,
		"warnings":              warnings,
		"warnings_total":        warningsTotal,
		"rate_limit":            rateLimitStatus,
		"server_time":           now,
	})
}

// GetUserDetailLogs returns server-paginated usage logs for a single user on the User Detail page.
func GetUserDetailLogs(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserProfileForAdmin(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	pageInfo := common.GetPageQuery(c)
	logType, _ := strconv.Atoi(c.Query("type"))
	modelName := c.Query("model_name")
	logs, total, err := model.GetUserLogs(id, logType, 0, 0, modelName, "", pageInfo.GetStartIdx(), pageInfo.GetPageSize(), "", "", "")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
}

type adminMaskedUserToken struct {
	Key                string   `json:"key"`
	AllowIPs           *string  `json:"allow_ips"`
	AutoGroups         []string `json:"auto_groups"`
	CrossGroupRetry    bool     `json:"cross_group_retry"`
	Id                 int      `json:"id"`
	UserId             int      `json:"user_id"`
	MaskedKey          string   `json:"masked_key"`
	Status             int      `json:"status"`
	Name               string   `json:"name"`
	CreatedTime        int64    `json:"created_time"`
	AccessedTime       int64    `json:"accessed_time"`
	ExpiredTime        int64    `json:"expired_time"`
	RemainQuota        int      `json:"remain_quota"`
	UsedQuota          int      `json:"used_quota"`
	UnlimitedQuota     bool     `json:"unlimited_quota"`
	Group              string   `json:"group"`
	ModelLimitsEnabled bool     `json:"model_limits_enabled"`
	ModelLimits        string   `json:"model_limits"`
}

func maskAdminUserToken(t *model.Token) adminMaskedUserToken {
	masked := "sk-" + model.MaskTokenKey(t.Key)
	if strings.HasPrefix(t.Key, "sk-") {
		masked = model.MaskTokenKey(t.Key)
	}
	autoGroups, _ := t.GetAutoGroups()
	return adminMaskedUserToken{
		Key: t.GetMaskedKey(), AllowIPs: t.AllowIps, AutoGroups: autoGroups, CrossGroupRetry: t.CrossGroupRetry,
		Id:                 t.Id,
		UserId:             t.UserId,
		MaskedKey:          masked,
		Status:             t.Status,
		Name:               t.Name,
		CreatedTime:        t.CreatedTime,
		AccessedTime:       t.AccessedTime,
		ExpiredTime:        t.ExpiredTime,
		RemainQuota:        t.RemainQuota,
		UsedQuota:          t.UsedQuota,
		UnlimitedQuota:     t.UnlimitedQuota,
		Group:              t.Group,
		ModelLimitsEnabled: t.ModelLimitsEnabled,
		ModelLimits:        t.ModelLimits,
	}
}

func GetUserDetailTokens(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	var tokens []*model.Token
	if err := model.DB.Where("user_id = ?", id).Order("id DESC").Find(&tokens).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]adminMaskedUserToken, 0, len(tokens))
	for _, tok := range tokens {
		items = append(items, maskAdminUserToken(tok))
	}
	common.ApiSuccess(c, items)
}

func UpdateUserDetailToken(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return
	}
	tokenId, err := strconv.Atoi(c.Param("token_id"))
	if err != nil || tokenId <= 0 {
		common.ApiErrorMsg(c, "invalid token id")
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	tok, err := model.GetTokenByIds(tokenId, userId)
	if err != nil || tok == nil {
		common.ApiErrorMsg(c, "token not found")
		return
	}
	var req struct {
		Name           *string `json:"name"`
		Status         *int    `json:"status"`
		RemainQuota    *int    `json:"remain_quota"`
		UnlimitedQuota *bool   `json:"unlimited_quota"`
		ExpiredTime    *int64  `json:"expired_time"`
		Group          *string `json:"group"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "invalid request payload")
		return
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			common.ApiErrorMsg(c, "token name cannot be empty")
			return
		}
		tok.Name = trimmed
	}
	if req.Status != nil {
		if *req.Status != common.TokenStatusEnabled && *req.Status != common.TokenStatusDisabled {
			common.ApiErrorMsg(c, "invalid token status")
			return
		}
		tok.Status = *req.Status
	}
	if req.RemainQuota != nil {
		if *req.RemainQuota < 0 {
			common.ApiErrorMsg(c, "remain quota cannot be negative")
			return
		}
		tok.RemainQuota = *req.RemainQuota
	}
	if req.UnlimitedQuota != nil {
		tok.UnlimitedQuota = *req.UnlimitedQuota
	}
	if req.ExpiredTime != nil {
		tok.ExpiredTime = *req.ExpiredTime
	}
	if req.Group != nil {
		tok.Group = strings.TrimSpace(*req.Group)
	}
	if err := tok.Update(); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, maskAdminUserToken(tok))
}

func DeleteUserDetailToken(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgUserInvalidId)
		return
	}
	tokenId, err := strconv.Atoi(c.Param("token_id"))
	if err != nil || tokenId <= 0 {
		common.ApiErrorMsg(c, "invalid token id")
		return
	}
	myRole := c.GetInt("role")
	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	if err := model.DeleteTokenById(tokenId, userId); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"deleted": true})
}
