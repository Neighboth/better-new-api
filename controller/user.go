package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/QuantumNous/new-api/constant"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

var (
	errUserPasswordUnset    = errors.New("user password is not set")
	errOriginalPasswordFail = errors.New("original password is incorrect")
)

func registerIPDailyLimit() int {
	raw := strings.TrimSpace(os.Getenv("REGISTER_IP_DAILY_LIMIT"))
	if raw == "" {
		return 8
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 8
	}
	return n
}

func Login(c *gin.Context) {
	if !common.PasswordLoginEnabled {
		common.ApiErrorI18n(c, i18n.MsgUserPasswordLoginDisabled)
		return
	}
	var loginRequest LoginRequest
	err := common.DecodeJson(c.Request.Body, &loginRequest)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	username := loginRequest.Username
	password := loginRequest.Password
	if username == "" || password == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user := model.User{
		Username: username,
		Password: password,
	}
	err = user.ValidateAndFill()
	if err != nil {
		switch {
		case errors.Is(err, model.ErrDatabase):
			common.SysLog(fmt.Sprintf("Login database error for user %s: %v", username, err))
			common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		case errors.Is(err, model.ErrUserEmptyCredentials):
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		default:
			go model.ObserveFailedLoginForAbuse(username, c.ClientIP())
			common.ApiErrorI18n(c, i18n.MsgUserUsernameOrPasswordError)
		}
		return
	}

	// 检查是否启用2FA
	twoFAEnabled, err := model.IsTwoFAEnabled(user.Id)
	if err != nil {
		common.SysLog(fmt.Sprintf("Login failed to load 2FA status for user %d: %v", user.Id, err))
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		return
	}
	if twoFAEnabled {
		expiresAt := time.Now().Add(5 * time.Minute)
		payload, err := common.Marshal(twoFALoginFlowPayload{AuthVersion: user.AuthVersion})
		if err != nil {
			common.ApiError(c, err)
			return
		}
		flowToken, _, err := model.CreateAuthFlow(model.AuthFlowCreate{
			Purpose:   model.AuthFlowPurposeTwoFALogin,
			UserId:    user.Id,
			Payload:   string(payload),
			ExpiresAt: expiresAt,
		})
		if err != nil {
			common.ApiError(c, err)
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"message": i18n.T(c, i18n.MsgUserRequire2FA),
			"success": true,
			"data": map[string]interface{}{
				"require_2fa": true,
				"flow_token":  flowToken,
				"expires_at":  expiresAt.Unix(),
			},
		})
		return
	}

	setupLogin(&user, c)
}

// loginMethodFromContext 根据请求路径推导登录方式，用于登录审计日志。
func loginMethodFromContext(c *gin.Context) string {
	switch c.FullPath() {
	case "/api/user/login":
		return "password"
	case "/api/user/login/2fa":
		return "2fa"
	case "/api/user/passkey/login/finish":
		return "passkey"
	case "/api/oauth/wechat":
		return "wechat"
	case "/api/oauth/telegram/login":
		return "telegram"
	case "/api/oauth/:provider":
		if provider := c.Param("provider"); provider != "" {
			return "oauth:" + provider
		}
		return "oauth"
	default:
		return "unknown"
	}
}

// recordLoginAudit 记录登录成功审计日志（对所有用户启用，仅记录成功，不记录失败）。
func recordLoginAudit(user *model.User, c *gin.Context) {
	method := loginMethodFromContext(c)
	ip := c.ClientIP()
	extra := map[string]interface{}{
		"login_method": method,
		"user_agent":   c.Request.UserAgent(),
	}
	content := fmt.Sprintf("Logged in successfully via %s", method)
	model.RecordLoginLog(user.Id, user.Username, content, ip, "login", map[string]interface{}{
		"method": method,
	}, extra)
}

// setupLogin creates a server-controlled login Session and returns the shared
// authentication bundle used by every login method.
func setupLogin(user *model.User, c *gin.Context) {
	setupLoginAtAuthVersion(user, 0, c)
}

func setupLoginAtAuthVersion(user *model.User, expectedAuthVersion int64, c *gin.Context) {
	completeDashboardLogin(user, expectedAuthVersion, c, oauthFlowPayload{})
}

func completeDashboardLogin(user *model.User, expectedAuthVersion int64, c *gin.Context, payload oauthFlowPayload) {
	if user == nil || user.Id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		return
	}
	model.ResolveExpiredRestriction(user)
	if !common.CanUserSignInDashboard(user.Status) {
		common.ApiErrorI18n(c, i18n.MsgAuthUserBanned)
		return
	}
	currentUser, err := model.GetUserById(user.Id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.ResolveExpiredRestriction(currentUser)
	var bundle *service.AuthBundle
	if expectedAuthVersion > 0 {
		bundle, err = service.CreateLoginSessionAtAuthVersion(
			user.Id,
			expectedAuthVersion,
			loginMethodFromContext(c),
			c.ClientIP(),
			c.Request.UserAgent(),
		)
	} else {
		bundle, err = service.CreateLoginSession(
			user.Id,
			loginMethodFromContext(c),
			c.ClientIP(),
			c.Request.UserAgent(),
		)
	}
	if err != nil {
		writeAuthSessionError(c, err)
		return
	}
	model.UpdateUserLastLoginAt(user.Id)
	go model.RecordUserIPAndDetect(user.Id, currentUser.Username, c.ClientIP(), c.Request.UserAgent(), "login")
	service.WriteRefreshCookie(c, bundle.RefreshToken)
	setAuthNoStore(c)
	recordLoginAudit(user, c)
	data := gin.H{
		"access_token":      bundle.AccessToken,
		"token_type":        bundle.TokenType,
		"access_expires_at": bundle.AccessExpiresAt,
		"session":           bundle.Session,
		"user":              buildSelfUserData(currentUser),
	}
	if link := payload.resumeDiscordLink(); link != "" {
		data["resume_discord_link"] = link
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "",
		"success": true,
		"data":    data,
	})
}

func Register(c *gin.Context) {
	if !common.RegisterEnabled {
		common.ApiErrorI18n(c, i18n.MsgUserRegisterDisabled)
		return
	}
	if !common.PasswordRegisterEnabled {
		common.ApiErrorI18n(c, i18n.MsgUserPasswordRegisterDisabled)
		return
	}
	var user model.User
	bodyBytes, readErr := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if readErr != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	// Honeypot + timing check: real users never fill the hidden website field,
	// and an immediate POST after page load is the signature of a scripted
	// client. Both checks stay silent so bots cannot learn which rule fired.
	var registrationProbe struct {
		Website       string `json:"website"`
		FormStartedAt int64  `json:"form_started_at"`
	}
	_ = common.Unmarshal(bodyBytes, &registrationProbe)
	if strings.TrimSpace(registrationProbe.Website) != "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if registrationProbe.FormStartedAt > 0 {
		elapsedMs := time.Now().UnixMilli() - registrationProbe.FormStartedAt
		if elapsedMs >= 0 && elapsedMs < 900 {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
	}
	if err := common.Unmarshal(bodyBytes, &user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user.Username = strings.TrimSpace(user.Username)
	user.Email = model.NormalizeEmail(user.Email)
	if user.Username == "" || (user.Email != "" && !isSafeEmailAddress(user.Email)) {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserInputInvalid, map[string]any{"Error": err.Error()})
		return
	}
	if limit := registerIPDailyLimit(); limit > 0 {
		recent := model.CountRegistrationsFromIP(c.ClientIP(), time.Now().Add(-24*time.Hour).Unix())
		if recent >= int64(limit) {
			common.ApiErrorI18n(c, i18n.MsgUserRegisterIPLimit)
			return
		}
	}
	if common.EmailVerificationEnabled {
		if user.Email == "" || user.VerificationCode == "" {
			common.ApiErrorI18n(c, i18n.MsgUserEmailVerificationRequired)
			return
		}
		if !common.VerifyCodeWithKey(user.Email, user.VerificationCode, common.EmailVerificationPurpose) {
			common.ApiErrorI18n(c, i18n.MsgUserVerificationCodeError)
			return
		}
		if err := model.EnsureEmailAvailable(user.Email, 0); err != nil {
			if errors.Is(err, model.ErrEmailAlreadyTaken) {
				common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyTaken)
				return
			}
			common.ApiErrorI18n(c, i18n.MsgDatabaseError)
			return
		}
	}
	emailForExistCheck := ""
	if common.EmailVerificationEnabled {
		emailForExistCheck = user.Email
	}
	exist, err := model.CheckUserExistOrDeleted(user.Username, emailForExistCheck)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgDatabaseError)
		common.SysLog(fmt.Sprintf("CheckUserExistOrDeleted error: %v", err))
		return
	}
	if exist {
		common.ApiErrorI18n(c, i18n.MsgUserExists)
		return
	}
	affCode := user.AffCode // this code is the inviter's code, not the user's own code
	inviterId, _ := model.GetUserIdByAffCode(affCode)
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.Username,
		InviterId:   inviterId,
		Role:        common.RoleCommonUser, // 明确设置角色为普通用户
	}
	if common.EmailVerificationEnabled {
		cleanUser.Email = user.Email
	}
	if err := cleanUser.Insert(inviterId); err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyTaken)
			return
		}
		common.ApiError(c, err)
		return
	}

	// 获取插入后的用户ID
	var insertedUser model.User
	if err := model.DB.Where("username = ?", cleanUser.Username).First(&insertedUser).Error; err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserRegisterFailed)
		return
	}
	EnforceBannedIPOnNewUser(&insertedUser, c.ClientIP())
	go model.RecordUserIPAndDetect(insertedUser.Id, insertedUser.Username, c.ClientIP(), c.Request.UserAgent(), "register")
	go model.ObserveRegistrationForDeepRisk(insertedUser.Id, insertedUser.Username, insertedUser.Email, inviterId, c.ClientIP())
	// 生成默认令牌
	if constant.GenerateDefaultToken {
		key, err := common.GenerateKey()
		if err != nil {
			common.ApiErrorI18n(c, i18n.MsgUserDefaultTokenFailed)
			common.SysLog("failed to generate token key: " + err.Error())
			return
		}
		// 生成默认令牌
		token := model.Token{
			UserId:             insertedUser.Id, // 使用插入后的用户ID
			Name:               cleanUser.Username + "的初始令牌",
			Key:                key,
			CreatedTime:        common.GetTimestamp(),
			AccessedTime:       common.GetTimestamp(),
			ExpiredTime:        -1,     // 永不过期
			RemainQuota:        500000, // 示例额度
			UnlimitedQuota:     true,
			ModelLimitsEnabled: false,
		}
		if setting.DefaultUseAutoGroup {
			token.Group = "auto"
		}
		if err := token.Insert(); err != nil {
			common.ApiErrorI18n(c, i18n.MsgCreateDefaultTokenErr)
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func GetAllUsers(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	sortOptions := model.NewUserSortOptions(c.Query("sort_by"), c.Query("sort_order"))
	users, total, err := model.GetAllUsers(pageInfo, sortOptions)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(users)

	common.ApiSuccess(c, pageInfo)
	return
}

func SearchUsers(c *gin.Context) {
	keyword := c.Query("keyword")
	group := c.Query("group")
	var role *int
	if roleStr := c.Query("role"); roleStr != "" {
		if parsed, err := strconv.Atoi(roleStr); err == nil {
			role = &parsed
		}
	}
	var status *int
	if statusStr := c.Query("status"); statusStr != "" {
		if parsed, err := strconv.Atoi(statusStr); err == nil {
			status = &parsed
		}
	}
	pageInfo := common.GetPageQuery(c)
	sortOptions := model.NewUserSortOptions(c.Query("sort_by"), c.Query("sort_order"))
	users, total, err := model.SearchUsers(keyword, group, role, status, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), sortOptions)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(users)
	common.ApiSuccess(c, pageInfo)
	return
}

func canManageTargetRole(myRole int, targetRole int) bool {
	return myRole == common.RoleRootUser || myRole > targetRole
}

func effectiveReferralUsedDisplay(user *model.User) int64 {
	if user == nil {
		return 0
	}
	if user.ReferralUsedDisplay > 0 {
		return user.ReferralUsedDisplay
	}
	// Historical fallback for users whose referral credits were spent before
	// the referral_used_display column was added.
	if user.RequestCount <= 0 {
		return 0
	}
	rset := operation_setting.GetReferralSetting()
	if rset == nil {
		return 0
	}
	var grantedReal int64
	var grantedDisplay int64
	if user.InviterId > 0 {
		invReal := int64(rset.InviteeReal)
		invDisp := int64(rset.InviteeDisplay)
		if !rset.Enabled || invDisp <= 0 {
			invDisp = invReal
		}
		grantedReal += invReal
		grantedDisplay += invDisp
	}
	if user.AffHistoryQuota > 0 {
		inviterReal := int64(rset.InviterReal)
		inviterDisp := int64(rset.InviterDisplay)
		if !rset.Enabled || inviterDisp <= 0 {
			inviterDisp = inviterReal
		}
		grantedReal += int64(user.AffHistoryQuota)
		if inviterReal > 0 && inviterDisp > 0 {
			grantedDisplay += int64(user.AffHistoryQuota) * inviterDisp / inviterReal
		} else {
			grantedDisplay += int64(user.AffHistoryQuota)
		}
	}
	if grantedDisplay > 0 && user.ReferralDisplay < grantedDisplay && user.ReferralQuota < grantedReal {
		return grantedDisplay - user.ReferralDisplay
	}
	return 0
}

func GetUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	user.ReferralUsedDisplay = effectiveReferralUsedDisplay(user)
	user.AdminPermissions = authz.Capabilities(user.Id, user.Role)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user,
	})
	return
}

func GenerateAccessToken(c *gin.Context) {
	id := c.GetInt("id")
	// get rand int 28-32
	randI := common.GetRandomInt(4)
	key, err := common.GenerateRandomKey(29 + randI)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgGenerateFailed)
		common.SysLog("failed to generate key: " + err.Error())
		return
	}
	if model.DB.Where("access_token = ?", key).First(&model.User{}).RowsAffected != 0 {
		common.ApiErrorI18n(c, i18n.MsgUuidDuplicate)
		return
	}

	if err := model.UpdateUserAccessToken(id, key); err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    key,
	})
	return
}

type TransferAffQuotaRequest struct {
	Quota int `json:"quota" binding:"required"`
}

func TransferAffQuota(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tran := TransferAffQuotaRequest{}
	if err := c.ShouldBindJSON(&tran); err != nil {
		common.ApiError(c, err)
		return
	}
	err = user.TransferAffQuotaToQuota(tran.Quota)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserTransferFailed, map[string]any{"Error": err.Error()})
		return
	}
	common.ApiSuccessI18n(c, i18n.MsgUserTransferSuccess, nil)
}

func GetAffCode(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if user.AffCode == "" {
		user.AffCode = common.GetRandomString(4)
		if err := user.Update(false); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user.AffCode,
	})
	return
}

func GetSelf(c *gin.Context) {
	id := c.GetInt("id")
	userRole := c.GetInt("role")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responseData := buildSelfUserData(user)
	// The authenticated role is loaded from GetUserCache. It should equal the
	// row role, but use it for capabilities so GetSelf and login/refresh remain
	// consistent with the authorization decision made for this request.
	permissions := calculateUserPermissions(userRole)
	permissions["admin_permissions"] = authz.Capabilities(id, userRole)
	responseData["permissions"] = permissions

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    responseData,
	})
	return
}

// referralExcludedChannelSummaries exposes the channels that invitation
// rewards may not use, so the wallet can explain which channels the reward
// balance does not cover, with names only (never keys or settings).
func referralExcludedChannelSummaries() []gin.H {
	ids := operation_setting.GetReferralSetting().ExcludedChannelIds
	if len(ids) == 0 {
		return []gin.H{}
	}
	channels, err := model.GetChannelsByIds(ids)
	if err != nil {
		return []gin.H{}
	}
	out := make([]gin.H, 0, len(channels))
	for _, ch := range channels {
		out = append(out, gin.H{"id": ch.Id, "name": ch.Name})
	}
	return out
}

// buildSelfUserData is the single safe dashboard-user DTO used by GetSelf,
// login and refresh. It intentionally excludes password, management PAT and
// administrator-only remarks.
func buildSelfUserData(user *model.User) map[string]interface{} {
	userSetting := user.GetSetting()
	permissions := calculateUserPermissions(user.Role)
	permissions["admin_permissions"] = authz.Capabilities(user.Id, user.Role)
	return map[string]interface{}{
		"id":                user.Id,
		"username":          user.Username,
		"display_name":      user.DisplayName,
		"avatar_url":        user.AvatarUrl,
		"role":              user.Role,
		"status":            user.Status,
		"ban_reason":        user.BanReason,
		"ban_until":         user.BanUntil,
		"banned_at":         user.BannedAt,
		"suspend_reason":    user.SuspendReason,
		"suspended_until":   user.SuspendedUntil,
		"suspended_at":      user.SuspendedAt,
		"warning_count":     user.WarningCount,
		"email":             user.Email,
		"github_id":         user.GitHubId,
		"discord_id":        user.DiscordId,
		"oidc_id":           user.OidcId,
		"wechat_id":         user.WeChatId,
		"telegram_id":       user.TelegramId,
		"linux_do_id":       user.LinuxDOId,
		"group":             user.Group,
		"quota":             user.Quota,
		"used_quota":        user.UsedQuota,
		"requests_balance":  user.RequestsBalance,
		"tokens_balance":    user.TokensBalance,
		"billing_priority":  userSetting.BillingPriority,
		"request_count":     user.RequestCount,
		"aff_code":          user.AffCode,
		"aff_count":         user.AffCount,
		"aff_quota":         user.AffQuota,
		"aff_history_quota": user.AffHistoryQuota,
		"referral_quota":    user.ReferralQuota,
		"referral_display": func() int64 {
			if user.ReferralDisplay > 0 {
				return user.ReferralDisplay
			}
			if user.ReferralQuota > 0 && user.ReferralUsedDisplay == 0 {
				if rset := operation_setting.GetReferralSetting(); rset != nil && rset.Enabled {
					return int64(rset.InviteeDisplay)
				}
			}
			return 0
		}(),
		"referral_used_display": effectiveReferralUsedDisplay(user),
		"referral_excluded_channels": func() interface{} {
			if user.Role >= common.RoleAdminUser {
				return referralExcludedChannelSummaries()
			}
			return []interface{}{}
		}(),
		"inviter_id":      user.InviterId,
		"setting":         user.Setting,
		"stripe_customer": user.StripeCustomer,
		"sidebar_modules": userSetting.SidebarModules, // 正确提取sidebar_modules字段
		"permissions":     permissions,
	}
}

// 计算用户权限的辅助函数
func calculateUserPermissions(userRole int) map[string]interface{} {
	permissions := map[string]interface{}{}

	// 根据用户角色计算权限
	if userRole == common.RoleRootUser {
		// 超级管理员不需要边栏设置功能
		permissions["sidebar_settings"] = false
		permissions["sidebar_modules"] = map[string]interface{}{}
	} else if userRole == common.RoleAdminUser {
		// 管理员可以设置边栏，但不包含系统设置功能
		permissions["sidebar_settings"] = true
		permissions["sidebar_modules"] = map[string]interface{}{
			"admin": map[string]interface{}{
				"setting": false, // 管理员不能访问系统设置
			},
		}
	} else {
		// 普通用户只能设置个人功能，不包含管理员区域
		permissions["sidebar_settings"] = true
		permissions["sidebar_modules"] = map[string]interface{}{
			"admin": false, // 普通用户不能访问管理员区域
		}
	}

	return permissions
}

// 根据用户角色生成默认的边栏配置
func generateDefaultSidebarConfig(userRole int) string {
	defaultConfig := map[string]interface{}{}

	// 聊天区域 - 所有用户都可以访问
	defaultConfig["chat"] = map[string]interface{}{
		"enabled":    true,
		"playground": true,
		"chat":       true,
	}

	// 控制台区域 - 所有用户都可以访问
	defaultConfig["console"] = map[string]interface{}{
		"enabled":    true,
		"detail":     true,
		"token":      true,
		"log":        true,
		"midjourney": true,
		"task":       true,
	}

	// 个人中心区域 - 所有用户都可以访问
	defaultConfig["personal"] = map[string]interface{}{
		"enabled":  true,
		"topup":    true,
		"personal": true,
	}

	// 管理员区域 - 根据角色决定
	if userRole == common.RoleAdminUser {
		// 管理员可以访问管理员区域，但不能访问系统设置
		defaultConfig["admin"] = map[string]interface{}{
			"enabled":    true,
			"channel":    true,
			"models":     true,
			"redemption": true,
			"user":       true,
			"setting":    false, // 管理员不能访问系统设置
		}
	} else if userRole == common.RoleRootUser {
		// 超级管理员可以访问所有功能
		defaultConfig["admin"] = map[string]interface{}{
			"enabled":    true,
			"channel":    true,
			"models":     true,
			"redemption": true,
			"user":       true,
			"setting":    true,
		}
	}
	// 普通用户不包含admin区域

	// 转换为JSON字符串
	configBytes, err := common.Marshal(defaultConfig)
	if err != nil {
		common.SysLog("生成默认边栏配置失败: " + err.Error())
		return ""
	}

	return string(configBytes)
}

func GetUserModels(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		id = c.GetInt("id")
	}
	user, err := model.GetUserCache(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	groups := service.GetUserUsableGroups(user.Group)
	group := c.Query("group")
	var groupsToQuery []string
	switch {
	case group == "":
		for g := range groups {
			groupsToQuery = append(groupsToQuery, g)
		}
	case group == "auto":
		if _, ok := groups[group]; ok {
			groupsToQuery = service.GetUserAutoGroup(user.Group)
		}
	default:
		if _, ok := groups[group]; ok {
			groupsToQuery = []string{group}
		}
	}
	enabledModels := service.GetGroupsEnabledModels(groupsToQuery)
	modelMap := make(map[string]bool, len(enabledModels))
	for _, m := range enabledModels {
		modelMap[m] = true
	}
	if model.IsByogGloballyEnabled() {
		if byogModels, err := model.GetAllByogModels(true); err == nil {
			for _, bm := range byogModels {
				if !modelMap[bm.ModelId] {
					enabledModels = append(enabledModels, bm.ModelId)
					modelMap[bm.ModelId] = true
				}
			}
		}
	}
	if aliases, err := model.ListUserModelAliases(id); err == nil {
		for _, alias := range aliases {
			if alias.Alias != "" && !modelMap[alias.Alias] {
				enabledModels = append(enabledModels, alias.Alias)
				modelMap[alias.Alias] = true
			}
		}
	}
	if service.IsFineTuningServingEnabled() {
		if activeJobs, err := model.ListUserActiveServingFineTuningJobs(id); err == nil {
			for _, job := range activeJobs {
				mID := strings.TrimSpace(job.FineTunedModel)
				if mID != "" && !modelMap[mID] {
					enabledModels = append(enabledModels, mID)
					modelMap[mID] = true
				}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    enabledModels,
	})
}

func UpdateUser(c *gin.Context) {
	var updatedUser model.User
	err := common.DecodeJson(c.Request.Body, &updatedUser)
	if err != nil || updatedUser.Id == 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	updatedUser.Username = strings.TrimSpace(updatedUser.Username)
	if updatedUser.Username == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if updatedUser.Password == "" {
		updatedUser.Password = "$I_LOVE_U" // make Validator happy :)
	}
	if err := common.Validate.Struct(&updatedUser); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserInputInvalid, map[string]any{"Error": err.Error()})
		return
	}
	originUser, err := model.GetUserById(updatedUser.Id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, originUser.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}

	targetRole := originUser.Role
	if updatedUser.Role != 0 && updatedUser.Role != originUser.Role {
		if c.GetBool("use_access_token") && (updatedUser.Role >= common.RoleAdminUser || originUser.Role >= common.RoleAdminUser) {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Personal access tokens cannot modify administrator or root roles. Please sign in through the dashboard.",
			})
			return
		}
		if !common.IsValidateRole(updatedUser.Role) {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		if myRole != common.RoleRootUser && updatedUser.Role >= myRole {
			common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
			return
		}
		targetRole = updatedUser.Role
		updatedUser.AuthVersion = originUser.AuthVersion + 1
	}
	updatedUser.Role = targetRole

	if updatedUser.Password == "$I_LOVE_U" {
		updatedUser.Password = "" // rollback to what it should be
	}
	updatePassword := updatedUser.Password != ""
	authzTouched := false
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := updatedUser.EditWithTx(tx, updatePassword); err != nil {
			return err
		}
		touched, err := updateAdminPermissionsForUserInTx(c, tx, updatedUser.Id, updatedUser.Role, updatedUser.AdminPermissions)
		authzTouched = touched
		return err
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	if authzTouched {
		if err := authz.ReloadPolicy(); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if updatedUser.AuthVersion > originUser.AuthVersion {
		if _, err := model.RevokeAllUserSessions(updatedUser.Id, "admin_user_update"); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if err := model.PublishUserAuthCache(updatedUser.Id); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, updatedUser.Id, "user.update", map[string]interface{}{
		"username": originUser.Username,
		"id":       updatedUser.Id,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

// UserBlocklistRequest is the channel and model blocklist that an
// administrator assigns to a user.
//
// The list is enforced by the relay: a request of that user is never routed
// through a blocked channel and never asks for a blocked model, and the
// fallback chain skips both. Only an administrator reads and writes it; the
// user cannot lift a block from the profile page.
type UserBlocklistRequest struct {
	BlockedChannels []int    `json:"blocked_channels"`
	BlockedModels   []string `json:"blocked_models"`
}

// userBlocklistTarget loads the user of the request and checks that the caller
// may manage it.
func userBlocklistTarget(c *gin.Context) (*model.User, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return nil, false
	}
	user, err := model.GetUserById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return nil, false
	}
	return user, true
}

// GetUserBlocklist returns the blocklist an administrator assigned to a user.
func GetUserBlocklist(c *gin.Context) {
	user, ok := userBlocklistTarget(c)
	if !ok {
		return
	}
	settings := user.GetSetting()
	channels := settings.BlockedChannels
	if channels == nil {
		channels = []int{}
	}
	models := settings.BlockedModels
	if models == nil {
		models = []string{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"blocked_channels": channels,
			"blocked_models":   models,
		},
	})
}

// UpdateUserBlocklist replaces the blocklist of a user.
//
// Only the two lists are written: the notification settings of the user and
// every other field of the setting document stay untouched, so an
// administrator that blocks a channel never resets the preferences of the
// account.
func UpdateUserBlocklist(c *gin.Context) {
	user, ok := userBlocklistTarget(c)
	if !ok {
		return
	}
	var req UserBlocklistRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	settings := user.GetSetting()
	settings.BlockedChannels = nil
	seen := make(map[int]bool, len(req.BlockedChannels))
	for _, channelId := range req.BlockedChannels {
		if channelId <= 0 || seen[channelId] {
			continue
		}
		seen[channelId] = true
		settings.BlockedChannels = append(settings.BlockedChannels, channelId)
	}
	settings.BlockedModels = nil
	seenModels := make(map[string]bool, len(req.BlockedModels))
	for _, modelName := range req.BlockedModels {
		trimmed := strings.TrimSpace(modelName)
		if trimmed == "" || seenModels[trimmed] {
			continue
		}
		seenModels[trimmed] = true
		settings.BlockedModels = append(settings.BlockedModels, trimmed)
	}

	if err := model.UpdateUserSetting(user.Id, settings); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
		return
	}
	recordManageAuditFor(c, user.Id, "user.blocklist", map[string]interface{}{
		"channels": len(settings.BlockedChannels),
		"models":   len(settings.BlockedModels),
	})
	common.ApiSuccessI18n(c, i18n.MsgSettingSaved, nil)
}

func AdminClearUserBinding(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	bindingType := strings.ToLower(strings.TrimSpace(c.Param("binding_type")))
	if bindingType == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}

	if err := user.ClearBinding(bindingType); err != nil {
		common.ApiError(c, err)
		return
	}

	recordManageAuditFor(c, user.Id, "user.binding_clear", map[string]interface{}{
		"bindingType": bindingType,
		"username":    user.Username,
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "success",
	})
}

// ClearSelfUserBinding lets an authenticated user remove one of their own
// built-in OAuth bindings. The user ID always comes from the authenticated
// session; clients cannot supply a target account ID.
func ClearSelfUserBinding(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		common.ApiErrorI18n(c, i18n.MsgAuthNotLoggedIn)
		return
	}

	bindingType := strings.ToLower(strings.TrimSpace(c.Param("binding_type")))
	switch bindingType {
	case "github", "discord", "oidc", "wechat", "telegram", "linuxdo":
	default:
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := user.ClearBinding(bindingType); err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "success"})
}

func UploadAvatar(c *gin.Context) {
	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "No file uploaded: " + err.Error()})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" && ext != ".gif" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Unsupported file format"})
		return
	}

	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Failed to read file: " + err.Error()})
		return
	}
	defer f.Close()

	fileBytes := make([]byte, file.Size)
	_, _ = f.Read(fileBytes)

	fileName := fmt.Sprintf("%d_%d_%s%s", userId, time.Now().UnixNano(), common.GetRandomString(6), ext)
	relPath := "uploads/avatars/" + fileName

	now := common.GetTimestamp()
	mf := model.ManagedFile{
		Path:      relPath,
		Name:      fileName,
		IsDir:     false,
		Size:      file.Size,
		Content:   fileBytes,
		CreatedAt: now,
		UpdatedAt: now,
	}
	model.DB.Create(&mf)

	newAvatarUrl := "/" + relPath

	CleanupUserAvatarFile(user.AvatarUrl)

	if err := model.DB.Model(&model.User{}).Where("id = ?", userId).Update("avatar_url", newAvatarUrl).Error; err != nil {
		common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    newAvatarUrl,
	})
}

func CleanupUserAvatarFile(avatarUrl string) {
	if avatarUrl == "" {
		return
	}
	cleanPath := strings.TrimPrefix(avatarUrl, "/")
	model.DB.Where("path = ?", cleanPath).Delete(&model.ManagedFile{})
	if strings.HasPrefix(avatarUrl, "/uploads/avatars/") {
		fileName := filepath.Base(avatarUrl)
		filePath := filepath.Join("uploads", "avatars", fileName)
		_ = os.Remove(filePath)
	}
}

func UpdateSelf(c *gin.Context) {
	var requestData map[string]interface{}
	if err := common.DecodeJson(c.Request.Body, &requestData); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	// 检查是否是用户设置更新请求 (sidebar_modules 或 language)
	if sidebarModules, sidebarExists := requestData["sidebar_modules"]; sidebarExists {
		userId := c.GetInt("id")
		user, err := model.GetUserById(userId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}

		// 获取当前用户设置
		currentSetting := user.GetSetting()

		// 更新sidebar_modules字段
		if sidebarModulesStr, ok := sidebarModules.(string); ok {
			currentSetting.SidebarModules = sidebarModulesStr
		}

		if err := model.UpdateUserSetting(user.Id, currentSetting); err != nil {
			common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
			return
		}

		common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
		return
	}

	// 头像 URL 更新请求（允许清空，故不走 struct Updates）
	if avatarUrl, avatarExists := requestData["avatar_url"]; avatarExists {
		userId := c.GetInt("id")
		if existingUser, err := model.GetUserById(userId, false); err == nil {
			avatarStr, _ := avatarUrl.(string)
			if existingUser.AvatarUrl != avatarStr {
				CleanupUserAvatarFile(existingUser.AvatarUrl)
			}
			if len(avatarStr) <= 512 {
				if err := model.DB.Model(&model.User{}).Where("id = ?", userId).Update("avatar_url", avatarStr).Error; err != nil {
					common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
					return
				}
			}
		}
		delete(requestData, "avatar_url")
		if len(requestData) == 0 {
			common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
			return
		}
	}

	// 检查是否是语言偏好更新请求
	if language, langExists := requestData["language"]; langExists {
		userId := c.GetInt("id")
		user, err := model.GetUserById(userId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}

		// 获取当前用户设置
		currentSetting := user.GetSetting()

		// 更新language字段
		if langStr, ok := language.(string); ok {
			currentSetting.Language = langStr
		}

		if err := model.UpdateUserSetting(user.Id, currentSetting); err != nil {
			common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
			return
		}

		common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
		return
	}

	// 检查是否是首选货币更新请求
	if preferredCurrency, currExists := requestData["preferred_currency"]; currExists {
		userId := c.GetInt("id")
		user, err := model.GetUserById(userId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}

		currentSetting := user.GetSetting()
		if currStr, ok := preferredCurrency.(string); ok {
			currentSetting.PreferredCurrency = strings.ToUpper(strings.TrimSpace(currStr))
		}

		if err := model.UpdateUserSetting(user.Id, currentSetting); err != nil {
			common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
			return
		}

		common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
		return
	}

	// 原有的用户信息更新逻辑
	var user model.User
	requestDataBytes, err := common.Marshal(requestData)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if err = common.Unmarshal(requestDataBytes, &user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	if user.Password == "" {
		user.Password = "$I_LOVE_U" // make Validator happy :)
	}
	if err := common.Validate.Struct(&user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidInput)
		return
	}

	cleanUser := model.User{
		Id:          c.GetInt("id"),
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.DisplayName,
		AvatarUrl:   user.AvatarUrl,
	}
	if cleanUser.AvatarUrl == "" {
		if existingUser, err := model.GetUserById(cleanUser.Id, false); err == nil {
			cleanUser.AvatarUrl = existingUser.AvatarUrl
		}
	}
	if user.Password == "$I_LOVE_U" {
		user.Password = "" // rollback to what it should be
		cleanUser.Password = ""
	}
	updatePassword, err := checkUpdatePassword(user.OriginalPassword, user.Password, cleanUser.Id)
	if err != nil {
		if errors.Is(err, errUserPasswordUnset) {
			common.ApiErrorI18n(c, i18n.MsgUserPasswordUnset)
			return
		}
		if errors.Is(err, errOriginalPasswordFail) {
			common.ApiErrorI18n(c, i18n.MsgUserOriginalPasswordError)
			return
		}
		common.ApiError(c, err)
		return
	}
	if updatePassword {
		identity, ok := middleware.GetSessionAuthIdentity(c)
		if !ok {
			common.ApiError(c, errors.New("当前认证方式不支持安全验证"))
			return
		}
		if err := model.DB.Transaction(func(tx *gorm.DB) error {
			return cleanUser.UpdateWithTx(tx, true)
		}); err != nil {
			common.ApiError(c, err)
			return
		}
		if err := model.PublishUserAuthCache(cleanUser.Id); err != nil {
			common.ApiError(c, err)
			return
		}
		bundle, err := service.AdvanceCurrentSessionToUserVersion(identity, "password_changed")
		if err != nil {
			common.ApiError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data": gin.H{
				"access_token":      bundle.AccessToken,
				"token_type":        bundle.TokenType,
				"access_expires_at": bundle.AccessExpiresAt,
				"session":           bundle.Session,
			},
		})
		return
	}
	if err := cleanUser.Update(false); err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
	return
}

func checkUpdatePassword(originalPassword string, newPassword string, userId int) (updatePassword bool, err error) {
	if newPassword == "" {
		return
	}
	var currentUser *model.User
	currentUser, err = model.GetUserById(userId, true)
	if err != nil {
		return
	}

	// 密码不为空,需要验证原密码
	if currentUser.Password == "" {
		err = errUserPasswordUnset
		return
	}
	if !common.ValidatePasswordAndHash(originalPassword, currentUser.Password) {
		err = errOriginalPasswordFail
		return
	}
	updatePassword = true
	return
}

func DeleteUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// Admin deletion must be able to purge an account that was previously
	// soft-deleted. This unscoped profile omits credentials and is used only
	// after the admin route has enforced user:delete permission.
	originUser, err := model.GetUserProfileForAdmin(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if myRole <= originUser.Role {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}
	CleanupUserAvatarFile(originUser.AvatarUrl)
	err = model.HardDeleteUserById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, originUser.Id, "user.delete", map[string]interface{}{
		"username": originUser.Username,
		"id":       originUser.Id,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func DeleteSelf(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	if user.Role == common.RoleRootUser {
		common.ApiErrorI18n(c, i18n.MsgUserCannotDeleteRootUser)
		return
	}

	CleanupUserAvatarFile(user.AvatarUrl)
	err = model.DeleteUserById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordUserSecurityAudit(c, id, "user.delete.self", map[string]interface{}{
		"username": user.Username,
		"email":    user.Email,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func CreateUser(c *gin.Context) {
	var user model.User
	err := common.DecodeJson(c.Request.Body, &user)
	user.Username = strings.TrimSpace(user.Username)
	if err != nil || user.Username == "" || user.Password == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserInputInvalid, map[string]any{"Error": err.Error()})
		return
	}
	if user.DisplayName == "" {
		user.DisplayName = user.Username
	}
	myRole := c.GetInt("role")
	if c.GetBool("use_access_token") && user.Role >= common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Personal access tokens cannot create administrator or root accounts. Please sign in through the dashboard.",
		})
		return
	}
	if user.Role >= myRole {
		common.ApiErrorI18n(c, i18n.MsgUserCannotCreateHigherLevel)
		return
	}
	// Check if an active (non-deleted) user with this username already exists so
	// administrators see a clean localized error instead of a raw SQL duplicate key error.
	var existingActiveCount int64
	if err := model.DB.Model(&model.User{}).Where("LOWER(username) = LOWER(?)", user.Username).Count(&existingActiveCount).Error; err == nil && existingActiveCount > 0 {
		common.ApiErrorI18n(c, i18n.MsgAlreadyExists)
		return
	}
	// Even for admin users, we cannot fully trust them!
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.DisplayName,
		Role:        user.Role, // 保持管理员设置的角色
	}
	authzTouched := false
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := model.ReleaseSoftDeletedUsername(tx, cleanUser.Username); err != nil {
			return err
		}
		if err := cleanUser.InsertWithTx(tx, 0); err != nil {
			return err
		}
		touched, err := updateAdminPermissionsForUserInTx(c, tx, cleanUser.Id, cleanUser.Role, user.AdminPermissions)
		authzTouched = touched
		return err
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	if authzTouched {
		if err := authz.ReloadPolicy(); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	cleanUser.FinishInsert(0)

	recordManageAuditFor(c, cleanUser.Id, "user.create", map[string]interface{}{
		"username": cleanUser.Username,
		"role":     cleanUser.Role,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func updateAdminPermissionsForUserInTx(c *gin.Context, tx *gorm.DB, userID int, userRole int, permissions map[string]map[string]bool) (bool, error) {
	if permissions == nil {
		if userRole < common.RoleAdminUser && c.GetInt("role") == common.RoleRootUser {
			return true, authz.ClearUserAuthorizationInTx(tx, userID)
		}
		return false, nil
	}
	if c.GetInt("role") != common.RoleRootUser {
		return false, fmt.Errorf("only root can update admin permissions")
	}
	if userRole < common.RoleAdminUser {
		return true, authz.ClearUserAuthorizationInTx(tx, userID)
	}
	return true, authz.SetUserPermissionsInTx(tx, userID, permissions)
}

type ManageRequest struct {
	Id          int    `json:"id"`
	Action      string `json:"action"`
	Value       int    `json:"value"`
	Mode        string `json:"mode"`
	Display     int64  `json:"display"`
	BalanceType string `json:"balance_type"`
}

// ManageUser Only admin user can do this
func ManageUser(c *gin.Context) {
	var req ManageRequest
	err := common.DecodeJson(c.Request.Body, &req)

	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user := model.User{
		Id: req.Id,
	}
	// Fill attributes
	model.DB.Unscoped().Where(&user).First(&user)
	if user.Id == 0 {
		common.ApiErrorI18n(c, i18n.MsgUserNotExists)
		return
	}
	myRole := c.GetInt("role")
	myId := c.GetInt("id")
	if req.Action == "delete" {
		if !authz.Can(myId, myRole, authz.UserDelete) {
			common.ApiErrorI18n(c, i18n.MsgAuthInsufficientPrivilege)
			return
		}
	} else {
		if !authz.Can(myId, myRole, authz.UserWrite) {
			common.ApiErrorI18n(c, i18n.MsgAuthInsufficientPrivilege)
			return
		}
	}
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}
	switch req.Action {
	case "disable":
		user.Status = common.UserStatusDisabled
		if user.Role == common.RoleRootUser {
			common.ApiErrorI18n(c, i18n.MsgUserCannotDisableRootUser)
			return
		}
	case "enable":
		user.Status = common.UserStatusEnabled
	case "delete":
		if user.Role == common.RoleRootUser {
			common.ApiErrorI18n(c, i18n.MsgUserCannotDeleteRootUser)
			return
		}
		if err := user.Delete(); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
		// 删除用户后，强制清理 Redis 中所有该用户令牌的缓存，
		// 避免已缓存的令牌在 TTL 过期前仍能通过 TokenAuth 校验。
		if err := model.InvalidateUserTokensCache(user.Id); err != nil {
			common.SysLog(fmt.Sprintf("failed to invalidate tokens cache for user %d: %s", user.Id, err.Error()))
		}
		recordManageAuditFor(c, user.Id, "user.manage", map[string]interface{}{
			"action":   req.Action,
			"username": user.Username,
			"id":       user.Id,
		})
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
		})
		return
	case "promote":
		if c.GetBool("use_access_token") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Personal access tokens cannot promote or demote user roles. Please sign in through the dashboard.",
			})
			return
		}
		if myRole != common.RoleRootUser {
			common.ApiErrorI18n(c, i18n.MsgUserAdminCannotPromote)
			return
		}
		if user.Role >= common.RoleAdminUser {
			common.ApiErrorI18n(c, i18n.MsgUserAlreadyAdmin)
			return
		}
		if user.Role == common.RoleCommonUser {
			user.Role = common.RoleResellerUser
		} else if user.Role == common.RoleResellerUser {
			user.Role = common.RoleAdminUser
		}
	case "demote":
		if c.GetBool("use_access_token") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Personal access tokens cannot promote or demote user roles. Please sign in through the dashboard.",
			})
			return
		}
		if user.Role == common.RoleRootUser {
			common.ApiErrorI18n(c, i18n.MsgUserCannotDemoteRootUser)
			return
		}
		if user.Role <= common.RoleCommonUser {
			common.ApiErrorI18n(c, i18n.MsgUserAlreadyCommon)
			return
		}
		if user.Role >= common.RoleAdminUser {
			user.Role = common.RoleResellerUser
		} else if user.Role == common.RoleResellerUser {
			user.Role = common.RoleCommonUser
		}
	case "set_referral_balance":
		// The administrator writes the real and the displayed referral
		// balance of the user. The plain wallet quota is not touched.
		if req.Value < 0 || req.Display < 0 {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		if err := model.SetReferralBalance(user.Id, int64(req.Value), req.Display); err != nil {
			common.ApiError(c, err)
			return
		}
		recordManageAuditFor(c, user.Id, "user.referral_balance_set", map[string]interface{}{
			"quota":   logger.LogQuota(req.Value),
			"display": logger.LogQuota(int(req.Display)),
		})
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
		})
		return
	case "add_quota":
		balanceType := req.BalanceType
		if balanceType == "" {
			balanceType = "wallet"
		}
		if req.Value < 0 || (req.Mode != "add" && req.Mode != "subtract" && req.Mode != "override") {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		if req.Mode != "override" && req.Value <= 0 {
			common.ApiErrorI18n(c, i18n.MsgUserQuotaChangeZero)
			return
		}
		switch balanceType {
		case "wallet":
			switch req.Mode {
			case "add":
				if err := model.IncreaseUserQuota(user.Id, req.Value, true); err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.quota_add", map[string]interface{}{
					"quota": logger.LogQuota(req.Value),
				})
			case "subtract":
				if err := model.DecreaseUserQuota(user.Id, req.Value, true); err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.quota_subtract", map[string]interface{}{
					"quota": logger.LogQuota(req.Value),
				})
			case "override":
				oldQuota := user.Quota
				if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("quota", req.Value).Error; err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.quota_override", map[string]interface{}{
					"from": logger.LogQuota(oldQuota),
					"to":   logger.LogQuota(req.Value),
				})
			}
		case "tokens":
			value := int64(req.Value)
			switch req.Mode {
			case "add":
				if err := model.IncreaseUserTokens(user.Id, value); err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.tokens_add", map[string]interface{}{"value": value})
			case "subtract":
				ok, err := model.TryReserveUserTokens(user.Id, value)
				if err != nil {
					common.ApiError(c, err)
					return
				}
				if !ok {
					common.ApiErrorI18n(c, i18n.MsgQuotaInsufficient)
					return
				}
				recordManageAuditFor(c, user.Id, "user.tokens_subtract", map[string]interface{}{"value": value})
			case "override":
				oldBalance := user.TokensBalance
				if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("tokens_balance", value).Error; err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.tokens_override", map[string]interface{}{
					"from": oldBalance,
					"to":   value,
				})
			}
		case "requests":
			switch req.Mode {
			case "add":
				if err := model.IncreaseUserRequests(user.Id, req.Value); err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.requests_add", map[string]interface{}{"value": req.Value})
			case "subtract":
				ok, err := model.TryReserveUserRequests(user.Id, req.Value)
				if err != nil {
					common.ApiError(c, err)
					return
				}
				if !ok {
					common.ApiErrorI18n(c, i18n.MsgQuotaInsufficient)
					return
				}
				recordManageAuditFor(c, user.Id, "user.requests_subtract", map[string]interface{}{"value": req.Value})
			case "override":
				oldBalance := user.RequestsBalance
				if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("requests_balance", req.Value).Error; err != nil {
					common.ApiError(c, err)
					return
				}
				recordManageAuditFor(c, user.Id, "user.requests_override", map[string]interface{}{
					"from": oldBalance,
					"to":   req.Value,
				})
			}
		default:
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
		})
		return
	default:
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	if req.Action == "demote" {
		if err := model.DB.Transaction(func(tx *gorm.DB) error {
			if err := user.UpdateWithTx(tx, false); err != nil {
				return err
			}
			return authz.ClearUserAuthorizationInTx(tx, user.Id)
		}); err != nil {
			common.ApiError(c, err)
			return
		}
		if err := authz.ReloadPolicy(); err != nil {
			common.ApiError(c, err)
			return
		}
		if err := model.PublishUserAuthCache(user.Id); err != nil {
			common.ApiError(c, err)
			return
		}
		if _, err := model.RevokeAllUserSessions(user.Id, "admin_demote"); err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		if err := user.Update(false); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	// Update/UpdateWithTx has already published the new user hash and revoked
	// browser sessions exactly once. Only PAT/relay token caches still need an
	// explicit invalidation; deleting the user hash here would discard the
	// freshly published auth-version floor.
	if err := model.InvalidateUserTokensCache(user.Id); err != nil {
		common.SysLog(fmt.Sprintf("failed to invalidate tokens cache for user %d: %s", user.Id, err.Error()))
	}
	recordManageAuditFor(c, user.Id, "user.manage", map[string]interface{}{
		"action":   req.Action,
		"username": user.Username,
		"id":       user.Id,
	})
	clearUser := model.User{
		Role:   user.Role,
		Status: user.Status,
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    clearUser,
	})
	return
}

type emailBindRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

func EmailBind(c *gin.Context) {
	var req emailBindRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiError(c, errors.New("invalid request body"))
		return
	}
	email := req.Email
	email = model.NormalizeEmail(email)
	code := req.Code
	user := model.User{
		Id: c.GetInt("id"),
	}
	if user.Id == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "not authenticated"})
		return
	}
	err := user.FillUserById()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !common.VerifyCodeWithKey(email, code, common.EmailVerificationPurpose) {
		common.ApiErrorI18n(c, i18n.MsgUserVerificationCodeError)
		return
	}
	if err := model.BindEmailToUser(&user, email); err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyTaken)
			return
		}
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

type topUpRequest struct {
	Key string `json:"key"`
}

var topUpLocks sync.Map
var topUpCreateLock sync.Mutex

type topUpTryLock struct {
	ch chan struct{}
}

func newTopUpTryLock() *topUpTryLock {
	return &topUpTryLock{ch: make(chan struct{}, 1)}
}

func (l *topUpTryLock) TryLock() bool {
	select {
	case l.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *topUpTryLock) Unlock() {
	select {
	case <-l.ch:
	default:
	}
}

func getTopUpLock(userID int) *topUpTryLock {
	if v, ok := topUpLocks.Load(userID); ok {
		return v.(*topUpTryLock)
	}
	topUpCreateLock.Lock()
	defer topUpCreateLock.Unlock()
	if v, ok := topUpLocks.Load(userID); ok {
		return v.(*topUpTryLock)
	}
	l := newTopUpTryLock()
	topUpLocks.Store(userID, l)
	return l
}

func TopUp(c *gin.Context) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		common.ApiErrorI18n(c, i18n.MsgPaymentComplianceRequired)
		return
	}

	id := c.GetInt("id")
	lock := getTopUpLock(id)
	if !lock.TryLock() {
		common.ApiErrorI18n(c, i18n.MsgUserTopUpProcessing)
		return
	}
	defer lock.Unlock()
	req := topUpRequest{}
	err := c.ShouldBindJSON(&req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	quota, redemptionType, err := model.RedeemWithType(req.Key, id)
	if err != nil {
		// 不向用户暴露兑换失败的细分原因，避免攻击者根据错误类型判断兑换码状态。
		go model.ObserveRedemptionFailureForAbuse(id, c.GetString("username"), c.ClientIP())
		code, messageKey := redeemErrorCode(err)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"code":    code,
			"message": i18n.T(c, messageKey),
		})
		logger.LogError(c, fmt.Sprintf("failed to redeem key %s for user %d: %s", req.Key, id, err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    quota,
		"type":    redemptionType,
	})
}

type UpdateUserSettingRequest struct {
	QuotaWarningType                 string  `json:"notify_type"`
	QuotaWarningThreshold            float64 `json:"quota_warning_threshold"`
	WebhookUrl                       string  `json:"webhook_url,omitempty"`
	WebhookSecret                    string  `json:"webhook_secret,omitempty"`
	NotificationEmail                string  `json:"notification_email,omitempty"`
	BarkUrl                          string  `json:"bark_url,omitempty"`
	GotifyUrl                        string  `json:"gotify_url,omitempty"`
	GotifyToken                      string  `json:"gotify_token,omitempty"`
	GotifyPriority                   int     `json:"gotify_priority,omitempty"`
	UpstreamModelUpdateNotifyEnabled *bool   `json:"upstream_model_update_notify_enabled,omitempty"`
	// MarketingEmailOptOut is the choice of the user about the promotional
	// messages of the installation. A request that does not carry the field
	// keeps the choice that the user made before.
	MarketingEmailOptOut       *bool `json:"marketing_email_opt_out,omitempty"`
	AcceptUnsetModelRatioModel bool  `json:"accept_unset_model_ratio_model"`
	RecordIpLog                bool  `json:"record_ip_log"`
	// Personal blocklists. A request that omits the fields keeps the previous
	// list, so a form that does not know them cannot wipe them.
	BlockedChannels *[]int    `json:"blocked_channels,omitempty"`
	BlockedModels   *[]string `json:"blocked_models,omitempty"`
}

func UpdateUserSetting(c *gin.Context) {
	var req UpdateUserSettingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	// 验证预警类型
	if req.QuotaWarningType != dto.NotifyTypeEmail && req.QuotaWarningType != dto.NotifyTypeWebhook && req.QuotaWarningType != dto.NotifyTypeBark && req.QuotaWarningType != dto.NotifyTypeGotify {
		common.ApiErrorI18n(c, i18n.MsgSettingInvalidType)
		return
	}

	// 验证预警阈值
	if req.QuotaWarningThreshold <= 0 {
		common.ApiErrorI18n(c, i18n.MsgQuotaThresholdGtZero)
		return
	}

	// 如果是webhook类型,验证webhook地址
	if req.QuotaWarningType == dto.NotifyTypeWebhook {
		if req.WebhookUrl == "" {
			common.ApiErrorI18n(c, i18n.MsgSettingWebhookEmpty)
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.WebhookUrl); err != nil {
			common.ApiErrorI18n(c, i18n.MsgSettingWebhookInvalid)
			return
		}
	}

	// 如果是邮件类型，验证邮箱地址
	if req.QuotaWarningType == dto.NotifyTypeEmail && req.NotificationEmail != "" {
		// 验证邮箱格式
		if !strings.Contains(req.NotificationEmail, "@") {
			common.ApiErrorI18n(c, i18n.MsgSettingEmailInvalid)
			return
		}
	}

	// 如果是Bark类型，验证Bark URL
	if req.QuotaWarningType == dto.NotifyTypeBark {
		if req.BarkUrl == "" {
			common.ApiErrorI18n(c, i18n.MsgSettingBarkUrlEmpty)
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.BarkUrl); err != nil {
			common.ApiErrorI18n(c, i18n.MsgSettingBarkUrlInvalid)
			return
		}
		// 检查是否是HTTP或HTTPS
		if !strings.HasPrefix(req.BarkUrl, "https://") && !strings.HasPrefix(req.BarkUrl, "http://") {
			common.ApiErrorI18n(c, i18n.MsgSettingUrlMustHttp)
			return
		}
	}

	// 如果是Gotify类型，验证Gotify URL和Token
	if req.QuotaWarningType == dto.NotifyTypeGotify {
		if req.GotifyUrl == "" {
			common.ApiErrorI18n(c, i18n.MsgSettingGotifyUrlEmpty)
			return
		}
		if req.GotifyToken == "" {
			common.ApiErrorI18n(c, i18n.MsgSettingGotifyTokenEmpty)
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.GotifyUrl); err != nil {
			common.ApiErrorI18n(c, i18n.MsgSettingGotifyUrlInvalid)
			return
		}
		// 检查是否是HTTP或HTTPS
		if !strings.HasPrefix(req.GotifyUrl, "https://") && !strings.HasPrefix(req.GotifyUrl, "http://") {
			common.ApiErrorI18n(c, i18n.MsgSettingUrlMustHttp)
			return
		}
	}

	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	existingSettings := user.GetSetting()
	upstreamModelUpdateNotifyEnabled := existingSettings.UpstreamModelUpdateNotifyEnabled
	if user.Role >= common.RoleAdminUser && req.UpstreamModelUpdateNotifyEnabled != nil {
		upstreamModelUpdateNotifyEnabled = *req.UpstreamModelUpdateNotifyEnabled
	}
	// The announcements of the installation are accepted by default. The choice
	// of the user is kept when the page of the settings does not send it: the
	// form of the notifications writes the whole document and a field that the
	// form does not know would turn the announcements back on.
	marketingEmailOptOut := existingSettings.MarketingEmailOptOut
	if req.MarketingEmailOptOut != nil {
		marketingEmailOptOut = *req.MarketingEmailOptOut
	}

	// 构建设置
	settings := dto.UserSetting{
		NotifyType:                       req.QuotaWarningType,
		QuotaWarningThreshold:            req.QuotaWarningThreshold,
		UpstreamModelUpdateNotifyEnabled: upstreamModelUpdateNotifyEnabled,
		AcceptUnsetRatioModel:            req.AcceptUnsetModelRatioModel,
		RecordIpLog:                      req.RecordIpLog,
		MarketingEmailOptOut:             marketingEmailOptOut,
	}

	// 如果是webhook类型,添加webhook相关设置
	if req.QuotaWarningType == dto.NotifyTypeWebhook {
		settings.WebhookUrl = req.WebhookUrl
		if req.WebhookSecret != "" {
			settings.WebhookSecret = req.WebhookSecret
		}
	}

	// 如果提供了通知邮箱，添加到设置中
	if req.QuotaWarningType == dto.NotifyTypeEmail && req.NotificationEmail != "" {
		settings.NotificationEmail = req.NotificationEmail
	}

	// 如果是Bark类型，添加Bark URL到设置中
	if req.QuotaWarningType == dto.NotifyTypeBark {
		settings.BarkUrl = req.BarkUrl
	}

	// 如果是Gotify类型，添加Gotify配置到设置中
	if req.QuotaWarningType == dto.NotifyTypeGotify {
		settings.GotifyUrl = req.GotifyUrl
		settings.GotifyToken = req.GotifyToken
		// Gotify优先级范围0-10，超出范围则使用默认值5
		if req.GotifyPriority < 0 || req.GotifyPriority > 10 {
			settings.GotifyPriority = 5
		} else {
			settings.GotifyPriority = req.GotifyPriority
		}
	}

	// Personal blocklists: only touched when the request carries them.
	settings.BlockedChannels = existingSettings.BlockedChannels
	settings.BlockedModels = existingSettings.BlockedModels
	if req.BlockedChannels != nil {
		settings.BlockedChannels = nil
		for _, channelId := range *req.BlockedChannels {
			if channelId > 0 {
				settings.BlockedChannels = append(settings.BlockedChannels, channelId)
			}
		}
	}
	if req.BlockedModels != nil {
		settings.BlockedModels = nil
		for _, modelName := range *req.BlockedModels {
			if trimmed := strings.TrimSpace(modelName); trimmed != "" {
				settings.BlockedModels = append(settings.BlockedModels, trimmed)
			}
		}
	}

	// 更新用户设置
	if err := model.UpdateUserSetting(user.Id, settings); err != nil {
		common.ApiErrorI18n(c, i18n.MsgUpdateFailed)
		return
	}

	common.ApiSuccessI18n(c, i18n.MsgSettingSaved, nil)
}

func GetUserBalancePackages(c *gin.Context) {
	userId := c.GetInt("id")
	packages, err := model.GetUserBalancePackages(userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    packages,
	})
}

func UserHeartbeat(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	if userId > 0 {
		service.RecordOnlinePresence(fmt.Sprintf("user:%d", userId))
	}
	if role >= common.RoleAdminUser && userId > 0 {
		model.RecordAdminActivity(userId)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

func PublicHeartbeat(c *gin.Context) {
	if userId := c.GetInt("id"); userId > 0 {
		service.RecordOnlinePresence(fmt.Sprintf("user:%d", userId))
		if c.GetInt("role") >= common.RoleAdminUser {
			model.RecordAdminActivity(userId)
		}
		c.JSON(http.StatusOK, gin.H{"success": true})
		return
	}
	var req struct {
		VisitorID string `json:"visitor_id"`
	}
	_ = common.DecodeJson(c.Request.Body, &req)
	vid := strings.TrimSpace(req.VisitorID)
	if len(vid) > 64 {
		vid = vid[:64]
	}
	if vid == "" {
		vid = fmt.Sprintf("%s|%s", strings.TrimSpace(c.ClientIP()), strings.TrimSpace(c.GetHeader("User-Agent")))
	}
	service.RecordOnlinePresence("guest:" + vid)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

func GetUserRateLimit(c *gin.Context) {
	userId := c.GetInt("id")
	if name := strings.TrimSpace(c.Query("model")); name != "" {
		group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
		if group == "" {
			var err error
			group, err = model.GetUserGroup(userId, true)
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"success": false})
				return
			}
		}
		if requested := strings.TrimSpace(c.Query("group")); requested != "" && requested != group {
			if !service.GroupInUserUsableGroups(group, requested) {
				c.JSON(http.StatusForbidden, gin.H{"success": false})
				return
			}
			group = requested
		}
		limits := []setting.WindowLimits{}
		for _, rule := range setting.ModelWindowsFor(group, service.ParseModelTags(name).Base) {
			limits = append(limits, rule.WindowLimits)
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, gin.H{"success": true, "data": limits})
		return
	}
	group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	if group == "" {
		if user, err := model.GetUserById(userId, false); err == nil && user != nil {
			group = user.Group
		}
	}
	if requested := strings.TrimSpace(c.Query("group")); requested != "" && requested != group {
		if !service.GroupInUserUsableGroups(group, requested) {
			c.JSON(http.StatusForbidden, gin.H{"success": false})
			return
		}
		group = requested
	}
	if c.Query("kind") == "concurrency" {
		status, err := middleware.GetUserConcurrencyStatus(c.Request.Context(), userId, group)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"success": false})
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, gin.H{"success": true, "data": status})
		return
	}
	status := middleware.GetUserRateLimitStatus(userId, group)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    status,
	})
}
