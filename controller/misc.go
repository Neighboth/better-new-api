package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

func TestStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	err := model.PingDB(ctx)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "数据库连接失败",
		})
		return
	}
	// 获取HTTP统计信息
	httpStats := middleware.GetStats()
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "Server is running",
		"http_stats": httpStats,
	})
	return
}

func resolveFullUrl(u string, c *gin.Context) string {
	u = strings.TrimSpace(u)
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "data:") {
		return u
	}
	base := strings.TrimRight(system_setting.ServerAddress, "/")
	if base == "" || strings.Contains(base, "localhost") {
		scheme := "http"
		if c != nil && (c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https") {
			scheme = "https"
		}
		host := "127.0.0.1:8080"
		if c != nil && c.Request.Host != "" {
			host = c.Request.Host
		}
		base = fmt.Sprintf("%s://%s", scheme, host)
	}
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return base + u
}

func GetStatus(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	sysName := getLocalizedMiscOption("SystemName", lang)
	footerHtml := getLocalizedMiscOption("Footer", lang)
	homePageContent := getLocalizedMiscOption("HomePageContent", lang)
	docsLink := getLocalizedMiscOption("DocsLink", lang)

	// Only snapshot local configuration while holding the option lock. A slow
	// dependency or client must not block sync/settings writers (and, behind a
	// waiting writer, every subsequent reader). Localized helpers acquire their
	// own read lock above: recursive RLock can deadlock when a writer is queued.
	common.OptionMapRWMutex.RLock()
	cs := *console_setting.GetConsoleSetting()
	general := operation_setting.GetGeneralSetting()
	currencies := append([]operation_setting.DisplayCurrencyOption(nil), general.DisplayCurrencies...)
	autoRates := general.AutoExchangeRates
	passkeySetting := system_setting.GetPasskeySettings()
	legalSetting := system_setting.GetLegalSettings()
	if sysName == "" {
		sysName = common.SystemName
	}
	if footerHtml == "" {
		footerHtml = common.Footer
	}
	if docsLink == "" {
		docsLink = operation_setting.GetGeneralSetting().DocsLink
	}

	data := gin.H{
		"version":                     common.Version,
		"start_time":                  common.StartTime,
		"email_verification":          common.EmailVerificationEnabled,
		"github_oauth":                common.GitHubOAuthEnabled,
		"github_client_id":            common.GitHubClientId,
		"discord_oauth":               system_setting.GetDiscordSettings().Enabled,
		"discord_link_enabled":        system_setting.GetDiscordSettings().Enabled && common.OptionMap["discord_bot.enabled"] == "true" && model.DiscordBotToken(common.OptionMap) != "",
		"discord_client_id":           system_setting.GetDiscordSettings().ClientId,
		"linuxdo_oauth":               common.LinuxDOOAuthEnabled,
		"linuxdo_client_id":           common.LinuxDOClientId,
		"linuxdo_minimum_trust_level": common.LinuxDOMinimumTrustLevel,
		"telegram_oauth":              common.TelegramOAuthEnabled,
		"telegram_bot_name":           common.TelegramBotName,
		"theme":                       "default",
		"system_name":                 sysName,
		"logo":                        resolveFullUrl(common.Logo, c),
		"logo_dark":                   resolveFullUrl(common.LogoDark, c),
		"favicon":                     resolveFullUrl(common.Favicon, c),
		"hide_header_site_name":       common.HideHeaderSiteName,
		"header_logo_height":          common.HeaderLogoHeight,
		"footer_html":                 footerHtml,
		"home_page_content":           homePageContent,
		"wechat_qrcode":               common.WeChatAccountQRCodeImageURL,
		"wechat_login":                common.WeChatAuthEnabled,
		"server_address":              system_setting.ServerAddress,
		"turnstile_check":             common.TurnstileCheckEnabled,
		"turnstile_site_key":          common.TurnstileSiteKey,
		"captcha_type":                common.GetEffectiveCaptchaType(),
		"captcha_fallback":            common.CaptchaFallbackEnabled(),
		"captcha_provider_order":      common.OptionMap["CaptchaProviderOrder"],
		"recaptcha_site_key":          common.RecaptchaSiteKey,
		"hcaptcha_site_key":           common.HCaptchaSiteKey,
		"altcha_enabled":              common.IsCaptchaProviderConfigured(common.CaptchaTypeAltcha),
		"mtcaptcha_site_key":          common.MTCaptchaSiteKey,
		"ticket_enabled":              operation_setting.IsTicketEnabled(),
		"announcement_bars":           common.OptionMap["AnnouncementBars"],
		"epay_providers":              common.OptionMap["EpayProviders"],
		"blog_enabled":                common.OptionMap["BlogEnabled"] == "true",
		"adsense_client_id":           common.OptionMap["AdSenseClientId"],
		"adsense_slot_id":             common.OptionMap["AdSenseSlotId"],
		"docs_link":                   docsLink,
		"quota_per_unit":              common.QuotaPerUnit,
		// 兼容旧前端：保留 display_in_currency，同时提供新的 quota_display_type
		"display_in_currency":           operation_setting.IsCurrencyDisplay(),
		"quota_display_type":            operation_setting.GetQuotaDisplayType(),
		"custom_currency_symbol":        operation_setting.GetGeneralSetting().CustomCurrencySymbol,
		"custom_currency_exchange_rate": operation_setting.GetGeneralSetting().CustomCurrencyExchangeRate,
		"auto_exchange_rates":           autoRates,
		"enable_batch_update":           common.BatchUpdateEnabled,
		"enable_drawing":                common.DrawingEnabled,
		"enable_task":                   common.TaskEnabled,
		"enable_data_export":            common.DataExportEnabled,
		"data_export_default_time":      common.DataExportDefaultTime,
		"default_collapse_sidebar":      common.DefaultCollapseSidebar,
		"mj_notify_enabled":             setting.MjNotifyEnabled,
		"chats":                         setting.Chats,
		"demo_site_enabled":             operation_setting.DemoSiteEnabled,
		"self_use_mode_enabled":         operation_setting.SelfUseModeEnabled,
		"register_enabled":              common.RegisterEnabled,
		"password_login_enabled":        common.PasswordLoginEnabled,
		"password_register_enabled":     common.PasswordRegisterEnabled,
		"default_use_auto_group":        setting.DefaultUseAutoGroup,

		"usd_exchange_rate": operation_setting.USDExchangeRate,
		"price":             operation_setting.Price,
		"stripe_unit_price": setting.StripeUnitPrice,

		// 面板启用开关
		"api_info_enabled":             cs.ApiInfoEnabled,
		"uptime_kuma_enabled":          cs.UptimeKumaEnabled,
		"announcements_enabled":        cs.AnnouncementsEnabled,
		"faq_enabled":                  cs.FAQEnabled,
		"group_rate_limit_box_enabled": cs.GroupRateLimitBoxEnabled,
		"model_tags_box_enabled":       cs.ModelTagsBoxEnabled,
		"model_tags_config":            cs.ModelTagsConfig,
		"pricing_page_config":          cs.PricingPageConfig,
		"web_search_enabled":           operation_setting.GetOnlineSearchSetting().Configured(),

		// 模块管理配置
		"HeaderNavModules":      common.OptionMap["HeaderNavModules"],
		"SidebarModulesAdmin":   common.OptionMap["SidebarModulesAdmin"],
		"SidebarModuleTags":     common.OptionMap["SidebarModuleTags"],
		"SidebarModuleTagColor": common.OptionMap["SidebarModuleTagColor"],
		"SidebarModuleLabels":   common.OptionMap["SidebarModuleLabels"],
		"CustomNavItems":        common.OptionMap["CustomNavItems"],

		"oidc_enabled":                system_setting.GetOIDCSettings().Enabled,
		"oidc_client_id":              system_setting.GetOIDCSettings().ClientId,
		"oidc_authorization_endpoint": system_setting.GetOIDCSettings().AuthorizationEndpoint,
		"oidc_display_name":           system_setting.GetOIDCSettings().GetEffectiveDisplayName(),
		"passkey_login":               passkeySetting.Enabled,
		"passkey_display_name":        passkeySetting.RPDisplayName,
		"passkey_rp_id":               passkeySetting.RPID,
		"passkey_origins":             passkeySetting.Origins,
		"passkey_allow_insecure":      passkeySetting.AllowInsecureOrigin,
		"passkey_user_verification":   passkeySetting.UserVerification,
		"passkey_attachment":          passkeySetting.AttachmentPreference,
		"setup":                       constant.Setup,
		"user_agreement_enabled":      legalSetting.UserAgreement != "" || hasAnyLegalOption("legal.user_agreement", "TermsOfService"),
		"privacy_policy_enabled":      legalSetting.PrivacyPolicy != "" || hasAnyLegalOption("legal.privacy_policy", "PrivacyPolicy"),
		"checkin_enabled":             operation_setting.GetCheckinSetting().Enabled,
	}
	common.OptionMapRWMutex.RUnlock()

	// Optional dependencies have separate budgets. A slow rate provider must
	// not consume the SQL budget, and disconnects cancel both waits.
	rateCtx, cancelRates := context.WithTimeout(c.Request.Context(), 2*time.Second)
	data["display_currencies"] = service.ResolveDisplayCurrencies(rateCtx, currencies, autoRates)
	cancelRates()
	dbCtx, cancelDB := context.WithTimeout(c.Request.Context(), 2*time.Second)
	data["subscriptions_enabled"] = hasEnabledSubscriptionPlans(dbCtx)
	data["byog_enabled"] = model.IsByogGloballyEnabledContext(dbCtx)
	cancelDB()

	// 根据启用状态注入可选内容
	// Parse the captured strings, not the mutable global configuration.
	if cs.AnnouncementsEnabled {
		data["announcements"] = console_setting.ParseAnnouncements(cs.Announcements)
	}
	for _, content := range []struct {
		key, raw string
		enabled  bool
	}{
		{"api_info", cs.ApiInfo, cs.ApiInfoEnabled},
		{"faq", cs.FAQ, cs.FAQEnabled},
	} {
		if !content.enabled {
			continue
		}
		items := []map[string]interface{}{}
		if content.raw != "" {
			_ = common.UnmarshalJsonStr(content.raw, &items)
		}
		data[content.key] = items
	}

	// Add enabled custom OAuth providers
	customProviders := oauth.GetEnabledCustomProviders()
	if len(customProviders) > 0 {
		type CustomOAuthInfo struct {
			Id                    int    `json:"id"`
			Name                  string `json:"name"`
			Slug                  string `json:"slug"`
			Icon                  string `json:"icon"`
			ClientId              string `json:"client_id"`
			AuthorizationEndpoint string `json:"authorization_endpoint"`
			Scopes                string `json:"scopes"`
		}
		providersInfo := make([]CustomOAuthInfo, 0, len(customProviders))
		for _, p := range customProviders {
			config := p.GetConfig()
			providersInfo = append(providersInfo, CustomOAuthInfo{
				Id:                    config.Id,
				Name:                  config.Name,
				Slug:                  config.Slug,
				Icon:                  config.Icon,
				ClientId:              config.ClientId,
				AuthorizationEndpoint: config.AuthorizationEndpoint,
				Scopes:                config.Scopes,
			})
		}
		data["custom_oauth_providers"] = providersInfo
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    data,
	})
	return
}

func hasEnabledSubscriptionPlans(ctx context.Context) bool {
	if model.DB == nil {
		return false
	}
	var count int64
	if err := model.DB.WithContext(ctx).Model(&model.SubscriptionPlan{}).Where("enabled = ?", true).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func GetNotice(c *gin.Context) {
	common.OptionMapRWMutex.RLock()
	notice, rawTranslations := common.OptionMap["Notice"], common.OptionMap["NoticeTranslations"]
	common.OptionMapRWMutex.RUnlock()
	translations, err := console_setting.ParseNoticeTranslations(rawTranslations)
	if err != nil {
		translations = map[string]map[string]string{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":      true,
		"message":      "",
		"data":         notice,
		"translations": translations,
	})
	return
}

func getLocalizedMiscOption(baseKey, lang string) string {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	val := strings.TrimSpace(common.OptionMap[baseKey+"_"+lang])
	if val == "" && (lang == "zh_CN" || lang == "zhCN") {
		val = strings.TrimSpace(common.OptionMap[baseKey+"_zhCN"])
		if val == "" {
			val = strings.TrimSpace(common.OptionMap[baseKey+"_zh_CN"])
		}
	}
	if val == "" && (lang == "zh_TW" || lang == "zhTW") {
		val = strings.TrimSpace(common.OptionMap[baseKey+"_zhTW"])
		if val == "" {
			val = strings.TrimSpace(common.OptionMap[baseKey+"_zh_TW"])
		}
	}
	if val == "" && lang != "en" {
		val = strings.TrimSpace(common.OptionMap[baseKey+"_en"])
	}
	if val == "" {
		val = strings.TrimSpace(common.OptionMap[baseKey])
	}
	return val
}

func hasAnyLegalOption(baseKeys ...string) bool {
	langs := []string{"tr", "en", "zh_CN", "zh_TW", "fr", "ru", "ja", "vi"}
	for _, base := range baseKeys {
		if strings.TrimSpace(common.OptionMap[base]) != "" {
			return true
		}
		for _, l := range langs {
			if strings.TrimSpace(common.OptionMap[base+"_"+l]) != "" {
				return true
			}
		}
	}
	return false
}

func GetAbout(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    getLocalizedMiscOption("About", lang),
	})
	return
}

func GetUserAgreement(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	val := getLocalizedMiscOption("legal.user_agreement", lang)
	if val == "" {
		val = getLocalizedMiscOption("TermsOfService", lang)
	}
	if val == "" {
		val = system_setting.GetLegalSettings().UserAgreement
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    val,
	})
	return
}

func GetPrivacyPolicy(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	val := getLocalizedMiscOption("legal.privacy_policy", lang)
	if val == "" {
		val = getLocalizedMiscOption("PrivacyPolicy", lang)
	}
	if val == "" {
		val = system_setting.GetLegalSettings().PrivacyPolicy
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    val,
	})
	return
}

func GetMidjourney(c *gin.Context) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    common.OptionMap["Midjourney"],
	})
	return
}

func GetHomePageContent(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    getLocalizedMiscOption("HomePageContent", lang),
	})
	return
}

func GetHomePageContentRaw(c *gin.Context) {
	lang := resolveRequestLanguage(c)
	content := getLocalizedMiscOption("HomePageContent", lang)
	if content == "" {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(""))
		return
	}
	// Safe navigation helper: makes sure normal links open in top window (_top)
	// while preserving explicit target="_blank" links in new tabs.
	// Does NOT inject any custom styling or CSS so user's own theme/layout is 100% intact.
	safeNavScript := `<script>(function(){document.addEventListener('click',function(e){var a=e.target&&e.target.closest?e.target.closest('a'):null;if(!a||!a.href)return;var target=a.getAttribute('target');if(!target||target===''){a.target='_top';}},true);})();</script>`
	if strings.Contains(strings.ToLower(content), "</body>") {
		content = strings.Replace(content, "</body>", safeNavScript+"</body>", 1)
	} else {
		content += safeNavScript
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-store, must-revalidate")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(content))
}

var strictSafeEmailRe = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,63}$`)

func isSafeEmailAddress(email string) bool {
	if len(email) == 0 || len(email) > 254 {
		return false
	}
	if strings.ContainsAny(email, "<>\"'`;()\\ \t\r\n") {
		return false
	}
	return strictSafeEmailRe.MatchString(email)
}

func SendEmailVerification(c *gin.Context) {
	email := model.NormalizeEmail(c.Query("email"))
	if !isSafeEmailAddress(email) || common.Validate.Var(email, "required,email") != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无效的邮箱地址",
		})
		return
	}
	localPart := parts[0]
	domainPart := parts[1]
	if common.EmailDomainRestrictionEnabled {
		allowed := false
		for _, domain := range common.EmailDomainWhitelist {
			if domainPart == domain {
				allowed = true
				break
			}
		}
		if !allowed {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"code":    "EMAIL_DOMAIN_WHITELIST",
				"message": "The administrator has enabled the email domain name whitelist, and your email address is not allowed due to special symbols or it's not in the whitelist.",
			})
			return
		}
	}
	if common.EmailAliasRestrictionEnabled {
		containsSpecialSymbols := strings.Contains(localPart, "+") || strings.Contains(localPart, ".")
		if containsSpecialSymbols {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"code":    "EMAIL_ALIAS_RESTRICTED",
				"message": "The administrator has enabled email alias restriction, and your email address was rejected because it contains special symbols.",
			})
			return
		}
	}

	if model.IsEmailAlreadyTaken(email) {
		common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyTaken)
		return
	}
	code := common.GenerateVerificationCode(6)
	if err := common.RegisterVerificationCodeWithKey(email, code, common.EmailVerificationPurpose); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "PUBLIC_AUTH_UNAVAILABLE", "message": i18n.T(c, i18n.MsgRetryLater)})
		return
	}
	lang := resolveEmailLanguage(c)
	verifyLink := fmt.Sprintf("%s/verify-code?code=%s", strings.TrimRight(system_setting.ServerAddress, "/"), code)
	subject, content := service.RenderEmail("verification", lang, map[string]string{
		"code":  code,
		"email": email,
		"link":  verifyLink,
	})
	userID := 0
	if existing, lookupErr := model.GetUniqueUserByEmail(email); lookupErr == nil && existing != nil {
		userID = existing.Id
	}
	err := common.SendEmailKind("verification", c.ClientIP(), userID, subject, email, content)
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

func resolveEmailLanguage(c *gin.Context) string {
	if lang := strings.TrimSpace(c.Query("lang")); lang != "" {
		return service.NormalizeEmailLang(lang)
	}
	if cookie, err := c.Cookie("i18nextLng"); err == nil && cookie != "" {
		return service.NormalizeEmailLang(cookie)
	}
	accept := c.GetHeader("Accept-Language")
	if strings.Contains(strings.ToLower(accept), "tr") {
		return "tr"
	}
	if strings.Contains(strings.ToLower(accept), "zh") {
		return "zh_CN"
	}
	return "en"
}

func SendPasswordResetEmail(c *gin.Context) {
	email := model.NormalizeEmail(c.Query("email"))
	if err := common.Validate.Var(email, "required,email"); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if user, err := model.GetUniqueUserByEmail(email); err == nil && user != nil {
		code := common.GenerateVerificationCode(0)
		if err := common.RegisterVerificationCodeWithKey(email, code, common.PasswordResetPurpose); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "PUBLIC_AUTH_UNAVAILABLE", "message": i18n.T(c, i18n.MsgRetryLater)})
			return
		}
		link := fmt.Sprintf("%s/user/reset?email=%s&token=%s", system_setting.ServerAddress, email, code)
		lang := resolveEmailLanguage(c)
		subject, content := service.RenderEmail("password_reset", lang, map[string]string{
			"link":  link,
			"email": email,
		})
		err := common.SendEmailKind("password_reset", c.ClientIP(), user.Id, subject, email, content)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("failed to send password reset email to %s: %s", email, err.Error()))
		}
	} else if err != nil && !errors.Is(err, model.ErrEmailNotFound) {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("skip password reset email for %s: %s", email, err.Error()))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func SendTestEmail(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		// Keep the old query-string form working for existing scripts.
		req.Email = c.Query("email")
	}
	email := model.NormalizeEmail(req.Email)
	if err := common.Validate.Var(email, "required,email"); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Email is required"})
		return
	}
	code := common.GenerateVerificationCode(6)
	lang := resolveEmailLanguage(c)
	verifyLink := fmt.Sprintf("%s/verify-code?code=%s", strings.TrimRight(system_setting.ServerAddress, "/"), code)
	subject, content := service.RenderEmail("verification", lang, map[string]string{
		"code":  code,
		"email": email,
		"link":  verifyLink,
	})
	err := common.SendEmailKind("test", c.ClientIP(), c.GetInt("id"), subject, email, content)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Test email sent successfully"})
}

type PasswordResetRequest struct {
	Email string `json:"email"`
	Token string `json:"token"`
}

func ResetPassword(c *gin.Context) {
	var req PasswordResetRequest
	err := common.DecodeJson(c.Request.Body, &req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	req.Email = model.NormalizeEmail(req.Email)
	if req.Email == "" || req.Token == "" {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if !common.VerifyCodeWithKey(req.Email, req.Token, common.PasswordResetPurpose) {
		common.ApiErrorI18n(c, i18n.MsgUserPasswordResetLinkInvalid)
		return
	}
	password := common.GenerateVerificationCode(12)
	err = model.ResetUserPasswordByEmail(req.Email, password)
	if err != nil {
		if errors.Is(err, model.ErrEmailNotFound) || errors.Is(err, model.ErrEmailAmbiguous) {
			common.ApiErrorI18n(c, i18n.MsgUserPasswordResetLinkInvalid)
			return
		}
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    password,
	})
	return
}

func GetExchangeRates(c *gin.Context) {
	force := c.Query("refresh") == "true"
	rates, err := service.GetExchangeRates(c.Request.Context(), force)
	if webRequestLimited(c, err) {
		return
	}
	if err != nil && len(rates) <= 1 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    rates,
	})
}
