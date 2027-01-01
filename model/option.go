package model

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/performance_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"gorm.io/gorm"
)

type Option struct {
	Key   string `json:"key" gorm:"primaryKey"`
	Value string `json:"value"`
}

func AllOption() ([]*Option, error) {
	var options []*Option
	var err error
	err = DB.Find(&options).Error
	return options, err
}

func InitOptionMap() {
	common.OptionMapRWMutex.Lock()
	common.OptionMap = make(map[string]string)

	// 添加原有的系统配置
	common.OptionMap["FileUploadPermission"] = strconv.Itoa(common.FileUploadPermission)
	common.OptionMap["FileDownloadPermission"] = strconv.Itoa(common.FileDownloadPermission)
	common.OptionMap["ImageUploadPermission"] = strconv.Itoa(common.ImageUploadPermission)
	common.OptionMap["ImageDownloadPermission"] = strconv.Itoa(common.ImageDownloadPermission)
	common.OptionMap["PasswordLoginEnabled"] = strconv.FormatBool(common.PasswordLoginEnabled)
	common.OptionMap["PasswordRegisterEnabled"] = strconv.FormatBool(common.PasswordRegisterEnabled)
	common.OptionMap["EmailVerificationEnabled"] = strconv.FormatBool(common.EmailVerificationEnabled)
	common.OptionMap["GitHubOAuthEnabled"] = strconv.FormatBool(common.GitHubOAuthEnabled)
	common.OptionMap["LinuxDOOAuthEnabled"] = strconv.FormatBool(common.LinuxDOOAuthEnabled)
	common.OptionMap["TelegramOAuthEnabled"] = strconv.FormatBool(common.TelegramOAuthEnabled)
	common.OptionMap["WeChatAuthEnabled"] = strconv.FormatBool(common.WeChatAuthEnabled)
	common.OptionMap["TurnstileCheckEnabled"] = strconv.FormatBool(common.TurnstileCheckEnabled)
	common.OptionMap["RegisterEnabled"] = strconv.FormatBool(common.RegisterEnabled)
	common.OptionMap["AutomaticDisableChannelEnabled"] = strconv.FormatBool(common.AutomaticDisableChannelEnabled)
	common.OptionMap["AutomaticEnableChannelEnabled"] = strconv.FormatBool(common.AutomaticEnableChannelEnabled)
	common.OptionMap["LogConsumeEnabled"] = strconv.FormatBool(common.LogConsumeEnabled)
	common.OptionMap["EnableBillingRequests"] = "true"
	common.OptionMap["EnableBillingTokens"] = "true"
	common.OptionMap["EnableBillingSubscription"] = "true"
	common.OptionMap["EnableBillingWallet"] = "true"
	common.OptionMap["DisplayInCurrencyEnabled"] = strconv.FormatBool(common.DisplayInCurrencyEnabled)
	common.OptionMap["DisplayTokenStatEnabled"] = strconv.FormatBool(common.DisplayTokenStatEnabled)
	common.OptionMap["DrawingEnabled"] = strconv.FormatBool(common.DrawingEnabled)
	common.OptionMap["TaskEnabled"] = strconv.FormatBool(common.TaskEnabled)
	common.OptionMap["DataExportEnabled"] = strconv.FormatBool(common.DataExportEnabled)
	common.OptionMap["ChannelDisableThreshold"] = strconv.FormatFloat(common.ChannelDisableThreshold, 'f', -1, 64)
	common.OptionMap["EmailDomainRestrictionEnabled"] = strconv.FormatBool(common.EmailDomainRestrictionEnabled)
	common.OptionMap["EmailAliasRestrictionEnabled"] = strconv.FormatBool(common.EmailAliasRestrictionEnabled)
	common.OptionMap["EmailGmailVerifierEnabled"] = strconv.FormatBool(common.EmailGmailVerifierEnabled)
	common.OptionMap["EmailDomainWhitelist"] = strings.Join(common.EmailDomainWhitelist, ",")
	common.OptionMap["SMTPServer"] = ""
	common.OptionMap["SMTPFrom"] = ""
	common.OptionMap["SMTPPort"] = strconv.Itoa(common.SMTPPort)
	common.OptionMap["SMTPAccount"] = ""
	common.OptionMap["SMTPToken"] = ""
	common.OptionMap["SMTPSSLEnabled"] = strconv.FormatBool(common.SMTPSSLEnabled)
	common.OptionMap["SMTPStartTLSEnabled"] = strconv.FormatBool(common.SMTPStartTLSEnabled)
	common.OptionMap["SMTPInsecureSkipVerify"] = strconv.FormatBool(common.SMTPInsecureSkipVerify)
	common.OptionMap["SMTPForceAuthLogin"] = strconv.FormatBool(common.SMTPForceAuthLogin)
	common.OptionMap["DKIMSelector"] = ""
	common.OptionMap["Notice"] = ""
	common.OptionMap["NoticeTranslations"] = "{}"
	common.OptionMap["About"] = ""
	common.OptionMap["HomePageContent"] = ""
	common.OptionMap["Footer"] = common.Footer
	common.OptionMap["SystemName"] = common.SystemName
	common.OptionMap["Logo"] = common.Logo
	common.OptionMap["LogoDark"] = common.LogoDark
	common.OptionMap["Favicon"] = common.Favicon
	common.OptionMap["legal.user_agreement"] = ""
	common.OptionMap["legal.privacy_policy"] = ""
	common.OptionMap["TermsOfService"] = ""
	common.OptionMap["PrivacyPolicy"] = ""
	common.OptionMap["HideHeaderSiteName"] = strconv.FormatBool(common.HideHeaderSiteName)
	common.OptionMap["HeaderLogoHeight"] = strconv.Itoa(common.HeaderLogoHeight)
	common.OptionMap["SidebarModuleTags"] = ""
	common.OptionMap["SidebarModuleTagColor"] = "#3b82f6"
	common.OptionMap["GoogleAnalyticsId"] = ""
	common.OptionMap["UmamiWebsiteId"] = ""
	common.OptionMap["UmamiScriptUrl"] = "https://analytics.umami.is/script.js"
	common.OptionMap["ClarityProjectId"] = ""
	for _, l := range []string{"tr", "en", "zh_CN", "zh_TW", "fr", "ru", "ja", "vi"} {
		common.OptionMap["SEOTitlePrefix_"+l] = ""
		common.OptionMap["SEODescription_"+l] = ""
		common.OptionMap["SEOKeywords_"+l] = ""
		common.OptionMap["PrivacyPolicy_"+l] = ""
		common.OptionMap["TermsOfService_"+l] = ""
		common.OptionMap["SystemName_"+l] = ""
		common.OptionMap["Footer_"+l] = ""
		common.OptionMap["About_"+l] = ""
		common.OptionMap["HomePageContent_"+l] = ""
		common.OptionMap["legal.user_agreement_"+l] = ""
		common.OptionMap["legal.privacy_policy_"+l] = ""
		common.OptionMap["EmailSubject_verification_"+l] = ""
		common.OptionMap["EmailBody_verification_"+l] = ""
		common.OptionMap["EmailSubject_password_reset_"+l] = ""
		common.OptionMap["EmailBody_password_reset_"+l] = ""
		common.OptionMap["EmailSubject_system_error_"+l] = ""
		common.OptionMap["EmailBody_system_error_"+l] = ""
		common.OptionMap["EmailSubject_quota_warning_"+l] = ""
		common.OptionMap["EmailBody_quota_warning_"+l] = ""
		common.OptionMap["EmailSubject_ticket_created_"+l] = ""
		common.OptionMap["EmailBody_ticket_created_"+l] = ""
		common.OptionMap["EmailSubject_ticket_replied_"+l] = ""
		common.OptionMap["EmailBody_ticket_replied_"+l] = ""
		common.OptionMap["EmailSubject_channel_disabled_"+l] = ""
		common.OptionMap["EmailBody_channel_disabled_"+l] = ""
		common.OptionMap["EmailSubject_video_expiry_"+l] = ""
		common.OptionMap["EmailBody_video_expiry_"+l] = ""
		common.OptionMap["EmailSubject_fine_tuning_expiry_"+l] = ""
		common.OptionMap["EmailBody_fine_tuning_expiry_"+l] = ""
		common.OptionMap["DocsLink_"+l] = ""
	}
	common.OptionMap["ServerAddress"] = ""
	common.OptionMap["WorkerUrl"] = system_setting.WorkerUrl
	common.OptionMap["WorkerValidKey"] = system_setting.WorkerValidKey
	common.OptionMap["WorkerAllowHttpImageRequestEnabled"] = strconv.FormatBool(system_setting.WorkerAllowHttpImageRequestEnabled)
	common.OptionMap["PayAddress"] = ""
	common.OptionMap["CustomCallbackAddress"] = ""
	common.OptionMap["EpayId"] = ""
	common.OptionMap["EpayKey"] = ""
	common.OptionMap["Price"] = strconv.FormatFloat(operation_setting.Price, 'f', -1, 64)
	common.OptionMap["USDExchangeRate"] = strconv.FormatFloat(operation_setting.USDExchangeRate, 'f', -1, 64)
	common.OptionMap["MinTopUp"] = strconv.Itoa(operation_setting.MinTopUp)
	common.OptionMap["StripeMinTopUp"] = strconv.Itoa(setting.StripeMinTopUp)
	common.OptionMap["StripeApiSecret"] = setting.StripeApiSecret
	common.OptionMap["StripeWebhookSecret"] = setting.StripeWebhookSecret
	common.OptionMap["StripePriceId"] = setting.StripePriceId
	common.OptionMap["StripeUnitPrice"] = strconv.FormatFloat(setting.StripeUnitPrice, 'f', -1, 64)
	common.OptionMap["StripePromotionCodesEnabled"] = strconv.FormatBool(setting.StripePromotionCodesEnabled)
	common.OptionMap["CreemApiKey"] = setting.CreemApiKey
	common.OptionMap["CreemProducts"] = setting.CreemProducts
	common.OptionMap["CreemTestMode"] = strconv.FormatBool(setting.CreemTestMode)
	common.OptionMap["CreemWebhookSecret"] = setting.CreemWebhookSecret
	common.OptionMap["WaffoEnabled"] = strconv.FormatBool(setting.WaffoEnabled)
	common.OptionMap["WaffoApiKey"] = setting.WaffoApiKey
	common.OptionMap["WaffoPrivateKey"] = setting.WaffoPrivateKey
	common.OptionMap["WaffoPublicCert"] = setting.WaffoPublicCert
	common.OptionMap["WaffoSandboxPublicCert"] = setting.WaffoSandboxPublicCert
	common.OptionMap["WaffoSandboxApiKey"] = setting.WaffoSandboxApiKey
	common.OptionMap["WaffoSandboxPrivateKey"] = setting.WaffoSandboxPrivateKey
	common.OptionMap["WaffoSandbox"] = strconv.FormatBool(setting.WaffoSandbox)
	common.OptionMap["WaffoMerchantId"] = setting.WaffoMerchantId
	common.OptionMap["WaffoNotifyUrl"] = setting.WaffoNotifyUrl
	common.OptionMap["WaffoReturnUrl"] = setting.WaffoReturnUrl
	common.OptionMap["WaffoSubscriptionReturnUrl"] = setting.WaffoSubscriptionReturnUrl
	common.OptionMap["WaffoCurrency"] = setting.WaffoCurrency
	common.OptionMap["WaffoUnitPrice"] = strconv.FormatFloat(setting.WaffoUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoMinTopUp"] = strconv.Itoa(setting.WaffoMinTopUp)
	common.OptionMap["WaffoPayMethods"] = setting.WaffoPayMethods2JsonString()
	common.OptionMap["WaffoPancakeMerchantID"] = setting.WaffoPancakeMerchantID
	common.OptionMap["WaffoPancakePrivateKey"] = setting.WaffoPancakePrivateKey
	common.OptionMap["WaffoPancakeReturnURL"] = setting.WaffoPancakeReturnURL
	common.OptionMap["WaffoPancakeUnitPrice"] = strconv.FormatFloat(setting.WaffoPancakeUnitPrice, 'f', -1, 64)
	common.OptionMap["WaffoPancakeMinTopUp"] = strconv.Itoa(setting.WaffoPancakeMinTopUp)
	common.OptionMap["WaffoPancakeStoreID"] = setting.WaffoPancakeStoreID
	common.OptionMap["WaffoPancakeProductID"] = setting.WaffoPancakeProductID
	common.OptionMap["TopupGroupRatio"] = common.TopupGroupRatio2JSONString()
	common.OptionMap["Chats"] = setting.Chats2JsonString()
	common.OptionMap["AutoGroups"] = setting.AutoGroups2JsonString()
	common.OptionMap["DefaultUseAutoGroup"] = strconv.FormatBool(setting.DefaultUseAutoGroup)
	common.OptionMap["MaxTokenAutoGroups"] = strconv.Itoa(setting.GetMaxTokenAutoGroups())
	common.OptionMap["PayMethods"] = operation_setting.PayMethods2JsonString()
	common.OptionMap["ShopierApiKey"] = setting.ShopierApiKey
	common.OptionMap["ShopierApiSecret"] = setting.ShopierApiSecret
	common.OptionMap["ShopierWebsiteIndex"] = setting.ShopierWebsiteIndex
	common.OptionMap["PayTRMerchantId"] = setting.PayTRMerchantId
	common.OptionMap["PayTRMerchantKey"] = setting.PayTRMerchantKey
	common.OptionMap["PayTRMerchantSalt"] = setting.PayTRMerchantSalt
	common.OptionMap["PayTRTestMode"] = strconv.FormatBool(setting.PayTRTestMode)
	common.OptionMap["PayPalClientId"] = setting.PayPalClientId
	common.OptionMap["PayPalClientSecret"] = setting.PayPalClientSecret
	common.OptionMap["PayPalMode"] = setting.PayPalMode
	common.OptionMap["IyzicoApiKey"] = setting.IyzicoApiKey
	common.OptionMap["IyzicoSecretKey"] = setting.IyzicoSecretKey
	common.OptionMap["IyzicoBaseUrl"] = setting.IyzicoBaseUrl
	common.OptionMap["ShopifyStoreDomain"] = setting.ShopifyStoreDomain
	common.OptionMap["ShopifyAccessToken"] = setting.ShopifyAccessToken
	common.OptionMap["ShopifyWebhookSecret"] = setting.ShopifyWebhookSecret
	common.OptionMap["GitHubClientId"] = ""
	common.OptionMap["GitHubClientSecret"] = ""
	common.OptionMap["TelegramBotToken"] = ""
	common.OptionMap["TelegramBotName"] = ""
	common.OptionMap["WeChatServerAddress"] = ""
	common.OptionMap["WeChatServerToken"] = ""
	common.OptionMap["WeChatAccountQRCodeImageURL"] = ""
	common.OptionMap["TurnstileSiteKey"] = common.TurnstileSiteKey
	common.OptionMap["TurnstileSecretKey"] = common.TurnstileSecretKey
	common.OptionMap["CaptchaType"] = common.CaptchaType
	common.OptionMap["RecaptchaSiteKey"] = common.RecaptchaSiteKey
	common.OptionMap["RecaptchaSecretKey"] = common.RecaptchaSecretKey
	common.OptionMap["HCaptchaSiteKey"] = common.HCaptchaSiteKey
	common.OptionMap["HCaptchaSecretKey"] = common.HCaptchaSecretKey
	common.OptionMap["AltchaHMACKey"] = common.AltchaHMACKey
	common.OptionMap["MTCaptchaSiteKey"] = common.MTCaptchaSiteKey
	common.OptionMap["MTCaptchaPrivateKey"] = common.MTCaptchaPrivateKey
	common.OptionMap["SEOTitlePrefix"] = ""
	common.OptionMap["SEODescription"] = ""
	common.OptionMap["SEOKeywords"] = ""
	common.OptionMap["SEOSocialImage"] = ""
	common.OptionMap["RobotsPolicy"] = "allow_all"
	common.OptionMap["RobotsCustomRules"] = ""
	common.OptionMap["LLMSTxt"] = ""
	common.OptionMap["LLMSFullTxt"] = ""
	common.OptionMap["SitemapCustomUrls"] = ""
	common.OptionMap["AdSenseClientId"] = ""
	common.OptionMap["AdSenseSlotId"] = ""
	common.OptionMap["BlogEnabled"] = "false"
	common.OptionMap["CaptchaFallbackEnabled"] = "false"
	common.OptionMap["AdsEnabled"] = "false"
	common.OptionMap["AdsMode"] = "both"
	common.OptionMap["AdsSurfaces"] = "blog,console,popup"
	common.OptionMap["AdsExemptGroups"] = ""
	common.OptionMap["AdsExemptUsers"] = "[]"
	common.OptionMap["QuotaForNewUser"] = strconv.Itoa(common.QuotaForNewUser)
	common.OptionMap["QuotaForInviter"] = strconv.Itoa(common.QuotaForInviter)
	common.OptionMap["QuotaForInvitee"] = strconv.Itoa(common.QuotaForInvitee)
	common.OptionMap["QuotaRemindThreshold"] = strconv.Itoa(common.QuotaRemindThreshold)
	common.OptionMap["PreConsumedQuota"] = strconv.Itoa(common.PreConsumedQuota)
	common.OptionMap["ModelRequestRateLimitCount"] = strconv.Itoa(setting.ModelRequestRateLimitCount)
	common.OptionMap["ModelRequestRateLimitDurationMinutes"] = strconv.Itoa(setting.ModelRequestRateLimitDurationMinutes)
	common.OptionMap["ModelRequestRateLimitSuccessCount"] = strconv.Itoa(setting.ModelRequestRateLimitSuccessCount)
	common.OptionMap["ModelRequestRateLimitGroup"] = setting.ModelRequestRateLimitGroup2JSONString()
	common.OptionMap["ModelRequestConcurrencyGroup"] = setting.ModelRequestConcurrencyGroup2JSONString()
	common.OptionMap["ModelRequestConcurrency"] = strconv.Itoa(setting.GetModelRequestConcurrency())
	common.OptionMap["ModelWindowRules"] = "[]"
	common.OptionMap["ModelRatio"] = ratio_setting.ModelRatio2JSONString()
	common.OptionMap["ModelPrice"] = ratio_setting.ModelPrice2JSONString()
	common.OptionMap["CacheRatio"] = ratio_setting.CacheRatio2JSONString()
	common.OptionMap["CreateCacheRatio"] = ratio_setting.CreateCacheRatio2JSONString()
	common.OptionMap["GroupRatio"] = ratio_setting.GroupRatio2JSONString()
	common.OptionMap["GroupGroupRatio"] = ratio_setting.GroupGroupRatio2JSONString()
	common.OptionMap["UserUsableGroups"] = setting.UserUsableGroups2JSONString()
	common.OptionMap["CompletionRatio"] = ratio_setting.CompletionRatio2JSONString()
	common.OptionMap["ImageRatio"] = ratio_setting.ImageRatio2JSONString()
	common.OptionMap["AudioRatio"] = ratio_setting.AudioRatio2JSONString()
	common.OptionMap["AudioCompletionRatio"] = ratio_setting.AudioCompletionRatio2JSONString()
	common.OptionMap["TopUpLink"] = common.TopUpLink
	//common.OptionMap["ChatLink"] = common.ChatLink
	//common.OptionMap["ChatLink2"] = common.ChatLink2
	common.OptionMap["QuotaPerUnit"] = strconv.FormatFloat(common.QuotaPerUnit, 'f', -1, 64)
	common.OptionMap["RetryTimes"] = strconv.Itoa(common.RetryTimes)
	common.OptionMap["DataExportInterval"] = strconv.Itoa(common.DataExportInterval)
	common.OptionMap["DataExportDefaultTime"] = common.DataExportDefaultTime
	common.OptionMap["ProxyPoolEnabled"] = "true"
	common.OptionMap["ProxyAutoTestIntervalMinutes"] = "60"
	common.OptionMap["ProxyAutoDisableUnhealthy"] = "false"
	common.OptionMap["ProxySourceRefreshEnabled"] = "true"
	common.OptionMap["DefaultCollapseSidebar"] = strconv.FormatBool(common.DefaultCollapseSidebar)
	common.OptionMap["MjNotifyEnabled"] = strconv.FormatBool(setting.MjNotifyEnabled)
	common.OptionMap["MjAccountFilterEnabled"] = strconv.FormatBool(setting.MjAccountFilterEnabled)
	common.OptionMap["MjModeClearEnabled"] = strconv.FormatBool(setting.MjModeClearEnabled)
	common.OptionMap["MjForwardUrlEnabled"] = strconv.FormatBool(setting.MjForwardUrlEnabled)
	common.OptionMap["MjActionCheckSuccessEnabled"] = strconv.FormatBool(setting.MjActionCheckSuccessEnabled)
	common.OptionMap["CheckSensitiveEnabled"] = strconv.FormatBool(setting.CheckSensitiveEnabled)
	common.OptionMap["DemoSiteEnabled"] = strconv.FormatBool(operation_setting.DemoSiteEnabled)
	common.OptionMap["SelfUseModeEnabled"] = strconv.FormatBool(operation_setting.SelfUseModeEnabled)
	common.OptionMap["ModelsAPIRequireKey"] = strconv.FormatBool(operation_setting.ModelsAPIRequireKey)
	common.OptionMap["ModelRequestRateLimitEnabled"] = strconv.FormatBool(setting.ModelRequestRateLimitEnabled)
	common.OptionMap["CheckSensitiveOnPromptEnabled"] = strconv.FormatBool(setting.CheckSensitiveOnPromptEnabled)
	common.OptionMap["StopOnSensitiveEnabled"] = strconv.FormatBool(setting.StopOnSensitiveEnabled)
	common.OptionMap["SensitiveWords"] = setting.SensitiveWordsToString()
	common.OptionMap["ModerationEnabled"] = strconv.FormatBool(setting.ModerationEnabled)
	common.OptionMap["ModerationPassThroughEnabled"] = strconv.FormatBool(setting.ModerationPassThroughEnabled)
	common.OptionMap["ModerationModels"] = setting.ModerationModelsToString()
	common.OptionMap["ModerationExemptModels"] = "[]"
	common.OptionMap["ModerationExemptGroups"] = "[]"
	common.OptionMap["ModerationExemptUsers"] = "[]"
	common.OptionMap["SensitiveExemptModels"] = "[]"
	common.OptionMap["SensitiveExemptGroups"] = "[]"
	common.OptionMap["SensitiveExemptUsers"] = "[]"
	common.OptionMap["StreamCacheQueueLength"] = strconv.Itoa(setting.StreamCacheQueueLength)
	common.OptionMap["AutomaticDisableKeywords"] = operation_setting.AutomaticDisableKeywordsToString()
	common.OptionMap["AutomaticDisableStatusCodes"] = operation_setting.AutomaticDisableStatusCodesToString()
	common.OptionMap["AutomaticRetryStatusCodes"] = operation_setting.AutomaticRetryStatusCodesToString()
	common.OptionMap["ExposeRatioEnabled"] = strconv.FormatBool(ratio_setting.IsExposeRatioEnabled())
	common.OptionMap["EnableBillingRequests"] = "true"
	common.OptionMap["EnableBillingTokens"] = "true"
	common.OptionMap["EnableBillingSubscription"] = "true"
	common.OptionMap["EnableBillingWallet"] = "true"
	common.OptionMap["BillingPoolModelFilterModeRequests"] = "none"
	common.OptionMap["BillingPoolModelsRequests"] = ""
	common.OptionMap["BillingPoolModelFilterModeTokens"] = "none"
	common.OptionMap["BillingPoolModelsTokens"] = ""
	common.OptionMap["BillingPoolModelFilterModeSubscription"] = "none"
	common.OptionMap["BillingPoolModelsSubscription"] = ""
	common.OptionMap["BillingPoolModelFilterModeWallet"] = "none"
	common.OptionMap["BillingPoolModelsWallet"] = ""
	common.OptionMap["CaptchaProviderOrder"] = "turnstile,recaptcha,hcaptcha,mtcaptcha,altcha,image"
	common.OptionMap["EpayProviders"] = "[]"
	common.OptionMap["TicketEnabled"] = "true"
	common.OptionMap["EnableDirectLinkTopup"] = "false"
	common.OptionMap["DirectLinkUrl"] = ""
	common.OptionMap["DirectLinkTitle"] = "Direct Link"
	common.OptionMap["DirectLinkDescription"] = ""
	common.OptionMap["DirectLinkMinTopup"] = "1"
	common.OptionMap["DirectLinkProviders"] = "[]"
	common.OptionMap["EnableCryptoTopup"] = "false"
	common.OptionMap["CryptoWallets"] = "[]"
	common.OptionMap["CryptoInstructions"] = ""
	common.OptionMap["CryptoMinTopup"] = "1"
	common.OptionMap["AnnouncementBars"] = "[]"
	common.OptionMap["model_deployment.priority"] = "deployments_first"
	common.OptionMap["model_deployment.ionet.idle_timeout_seconds"] = "300"
	common.OptionMap["model_deployment.huggingface.idle_timeout_seconds"] = "300"
	common.OptionMap["model_deployment.hostinger.enabled"] = "false"
	common.OptionMap["model_deployment.hostinger.api_key"] = ""
	common.OptionMap["model_deployment.hostinger.idle_timeout_seconds"] = "300"
	common.OptionMap["model_deployment.runpod.enabled"] = "false"
	common.OptionMap["model_deployment.runpod.api_key"] = ""
	common.OptionMap["model_deployment.runpod.idle_timeout_seconds"] = "300"
	common.OptionMap["model_deployment.colab.enabled"] = "false"
	common.OptionMap["model_deployment.colab.access_token"] = ""
	common.OptionMap["model_deployment.colab.refresh_token"] = ""
	common.OptionMap["model_deployment.colab.token_expires_at"] = ""
	common.OptionMap["model_deployment.colab.account_email"] = ""
	common.OptionMap["model_deployment.colab.project_id"] = ""
	common.OptionMap["model_deployment.colab.region"] = "us-central1"
	common.OptionMap["model_deployment.colab.hardware"] = "NVIDIA_TESLA_T4"
	common.OptionMap["model_deployment.colab.idle_timeout_seconds"] = "300"
	common.OptionMap["model_deployment.kaggle.enabled"] = "false"
	common.OptionMap["model_deployment.kaggle.username"] = ""
	common.OptionMap["model_deployment.kaggle.api_key"] = ""
	common.OptionMap["model_deployment.kaggle.accelerator"] = "NvidiaTeslaT4"
	common.OptionMap["model_deployment.kaggle.idle_timeout_seconds"] = "300"

	// 自动添加所有注册的模型配置
	modelConfigs := config.GlobalConfig.ExportAllConfigs()
	for k, v := range modelConfigs {
		common.OptionMap[k] = v
	}

	common.OptionMapRWMutex.Unlock()
	loadOptionsFromDatabase()
}

func loadOptionsFromDatabase() {
	discordOptionsMu.Lock()
	options, err := AllOption()
	if err == nil {
		publishDiscordOptions(options)
		publishModelAccess(options)
	}
	discordOptionsMu.Unlock()
	for _, option := range options {
		if IsDiscordOption(option.Key) || IsModelAccessOption(option.Key) {
			continue
		}
		err := updateOptionMap(option.Key, option.Value)
		if err != nil {
			common.SysLog("failed to update option map: " + err.Error())
		}
	}
}

func SyncOptions(frequency int, afterSync func()) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog("syncing options from database")
		loadOptionsFromDatabase()
		afterSync()
	}
}

func validateOptionValue(key string, value string) error {
	if strings.HasPrefix(key, "public_auth_setting.") {
		field := strings.TrimPrefix(key, "public_auth_setting.")
		if strings.HasSuffix(field, "_enabled") {
			if value != "true" && value != "false" {
				return fmt.Errorf("public auth limit switches must be true or false")
			}
			return nil
		}
		v, err := strconv.Atoi(value)
		if err != nil || v < 0 || v > 1_000_000 {
			return fmt.Errorf("public auth limit values must be between 0 and 1000000")
		}
		if strings.HasSuffix(field, "window_seconds") || strings.HasSuffix(field, "cooldown_seconds") {
			if v > 86400 {
				return fmt.Errorf("public auth time windows must be between 0 and 86400 seconds")
			}
		}
		return nil
	}
	switch key {
	case "playground_setting.studio_discord_gate_regex":
		_, err := operation_setting.CompileModelAccessRegex(value)
		return err
	case "ModelWindowRules":
		_, err := setting.ParseModelWindows(value)
		return err
	case "ProxyAutoTestIntervalMinutes":
		if v, err := strconv.Atoi(value); err != nil || v < 1 || v > 1440 {
			return fmt.Errorf("proxy check interval must be 1–1440 minutes")
		}
	case "online_search_setting.engine":
		switch value {
		case "disabled", "searxng", "wikipedia", "duckduckgo":
			return nil
		default:
			return fmt.Errorf("unknown web search engine")
		}
	case "online_search_setting.searxng_engines":
		if len(value) > 256 {
			return fmt.Errorf("SearXNG engines must be at most 256 characters")
		}
		for _, r := range value {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != ' ' && r != ',' && r != '-' && r != '_' && r != '.' {
				return fmt.Errorf("SearXNG engines may only contain lowercase letters, numbers, spaces, commas, dots, dashes and underscores")
			}
		}
	case "playground_setting.image_models", "playground_setting.video_models":
		var models []operation_setting.MediaModel
		if err := common.UnmarshalJsonStr(value, &models); err != nil {
			return fmt.Errorf("invalid Studio model settings")
		}
		for _, model := range models {
			limits := model.ReferenceFileLimits
			for _, value := range []int{limits.ImageMaxMiB, limits.AudioMaxMiB, limits.VideoMaxMiB} {
				if value < 0 || value > 256 {
					return fmt.Errorf("Studio reference limits must be between 1 and 256 MiB, or 0 for the default")
				}
			}
			for format, value := range limits.FormatMaxMiB {
				if !operation_setting.IsKnownStudioReferenceFormat(format) {
					return fmt.Errorf("invalid Studio reference format")
				}
				if value < 0 || value > 256 {
					return fmt.Errorf("invalid Studio reference format or MiB limit")
				}
			}
			for _, format := range limits.AllowedFormats {
				if !operation_setting.IsKnownStudioReferenceFormat(format) {
					return fmt.Errorf("invalid Studio reference format")
				}
			}
		}
		return nil
	case "video_storage_setting.watermark_config":
		return operation_setting.ValidateVideoWatermarkConfig(value)
	case "NoticeTranslations":
		_, err := console_setting.ParseNoticeTranslations(value)
		return err
	case "console_setting.api_info":
		return console_setting.ValidateConsoleSettings(value, "ApiInfo")
	case "console_setting.announcements":
		return console_setting.ValidateConsoleSettings(value, "Announcements")
	case "console_setting.faq":
		return console_setting.ValidateConsoleSettings(value, "FAQ")
	}
	if key == operation_setting.ToolPriceOptionKey {
		return operation_setting.ValidateToolPricesJSON(value)
	}
	if key == operation_setting.ChannelTestConcurrencyOptionKey {
		return operation_setting.ValidateChannelTestConcurrency(value)
	}
	if key == "MaxTokenAutoGroups" {
		return setting.ValidateMaxTokenAutoGroups(value)
	}
	return nil
}

func UpdateOption(key string, value string) error {
	if IsDiscordOption(key) || IsModelAccessOption(key) {
		return UpdateOptionsBulk(map[string]string{key: value})
	}
	if err := validateOptionValue(key, value); err != nil {
		return err
	}
	// Save to database first
	option := Option{
		Key: key,
	}
	// https://gorm.io/docs/update.html#Save-All-Fields
	if err := DB.FirstOrCreate(&option, Option{Key: key}).Error; err != nil {
		return err
	}
	option.Value = value
	// Save is a combination function.
	// If save value does not contain primary key, it will execute Create,
	// otherwise it will execute Update (with all fields).
	if err := DB.Save(&option).Error; err != nil {
		return err
	}
	// Update OptionMap
	return updateOptionMap(key, value)
}

// UpdateOptionsBulk persists multiple key/value pairs in a single database
// transaction, then dispatches them through updateOptionMap in one pass. If
// any DB write fails the whole transaction rolls back and no in-memory state
// is touched - safe for callers that must commit a set of related options
// atomically (e.g. payment gateway binding).
func UpdateOptionsBulk(values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	withDiscord := false
	var accessRows []*Option
	for key, value := range values {
		withDiscord = withDiscord || IsDiscordOption(key)
		if IsModelAccessOption(key) {
			accessRows = append(accessRows, &Option{Key: key, Value: value})
		}
		if err := validateOptionValue(key, value); err != nil {
			return err
		}
	}
	var discordRows []*Option
	if withDiscord || len(accessRows) > 0 {
		discordOptionsMu.Lock()
		defer discordOptionsMu.Unlock()
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if withDiscord {
			var err error
			discordRows, err = saveDiscordOptions(tx, values)
			if err != nil {
				return err
			}
		}
		for k, v := range values {
			if IsDiscordOption(k) {
				continue
			}
			option := Option{Key: k}
			if err := tx.FirstOrCreate(&option, Option{Key: k}).Error; err != nil {
				return err
			}
			option.Value = v
			if err := tx.Save(&option).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if withDiscord {
		publishDiscordOptions(discordRows)
	}
	if len(accessRows) > 0 {
		publishModelAccess(accessRows)
	}
	for k, v := range values {
		if IsDiscordOption(k) || IsModelAccessOption(k) {
			continue
		}
		if err := updateOptionMap(k, v); err != nil {
			return err
		}
	}
	return nil
}

func updateOptionMap(key string, value string) (err error) {
	if key == retiredThemeOptionKey {
		common.OptionMapRWMutex.Lock()
		delete(common.OptionMap, key)
		common.OptionMapRWMutex.Unlock()
		return nil
	}
	// Whitelist enumerated values so typos cannot wedge the ads pipeline.
	if key == "AdsMode" && value != "adsense" && value != "custom" && value != "both" {
		value = "both"
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	common.OptionMap[key] = value

	// 检查是否是模型配置 - 使用更规范的方式处理
	if handleConfigUpdate(key, value) {
		return nil // 已由配置系统处理
	}

	// 处理传统配置项...
	if strings.HasSuffix(key, "Permission") {
		intValue, _ := strconv.Atoi(value)
		switch key {
		case "FileUploadPermission":
			common.FileUploadPermission = intValue
		case "FileDownloadPermission":
			common.FileDownloadPermission = intValue
		case "ImageUploadPermission":
			common.ImageUploadPermission = intValue
		case "ImageDownloadPermission":
			common.ImageDownloadPermission = intValue
		}
	}
	if strings.HasSuffix(key, "Enabled") || key == "DefaultCollapseSidebar" || key == "DefaultUseAutoGroup" || key == "SMTPForceAuthLogin" || key == "SMTPInsecureSkipVerify" || key == "HideHeaderSiteName" || key == "ModelsAPIRequireKey" {
		boolValue := value == "true"
		switch key {
		case "PasswordRegisterEnabled":
			common.PasswordRegisterEnabled = boolValue
		case "PasswordLoginEnabled":
			common.PasswordLoginEnabled = boolValue
		case "EmailVerificationEnabled":
			common.EmailVerificationEnabled = boolValue
		case "GitHubOAuthEnabled":
			common.GitHubOAuthEnabled = boolValue
		case "LinuxDOOAuthEnabled":
			common.LinuxDOOAuthEnabled = boolValue
		case "WeChatAuthEnabled":
			common.WeChatAuthEnabled = boolValue
		case "TelegramOAuthEnabled":
			common.TelegramOAuthEnabled = boolValue
		case "TurnstileCheckEnabled":
			common.TurnstileCheckEnabled = boolValue
		case "RegisterEnabled":
			common.RegisterEnabled = boolValue
		case "EmailDomainRestrictionEnabled":
			common.EmailDomainRestrictionEnabled = boolValue
		case "EmailAliasRestrictionEnabled":
			common.EmailAliasRestrictionEnabled = boolValue
		case "EmailGmailVerifierEnabled":
			common.EmailGmailVerifierEnabled = boolValue
		case "AutomaticDisableChannelEnabled":
			common.AutomaticDisableChannelEnabled = boolValue
		case "AutomaticEnableChannelEnabled":
			common.AutomaticEnableChannelEnabled = boolValue
		case "LogConsumeEnabled":
			common.LogConsumeEnabled = boolValue
		case "DisplayInCurrencyEnabled":
			// 兼容旧字段：同步到新配置 general_setting.quota_display_type（运行时生效）
			// true -> USD, false -> TOKENS
			newVal := "USD"
			if !boolValue {
				newVal = "TOKENS"
			}
			if cfg := config.GlobalConfig.Get("general_setting"); cfg != nil {
				_ = config.UpdateConfigFromMap(cfg, map[string]string{"quota_display_type": newVal})
			}
		case "DisplayTokenStatEnabled":
			common.DisplayTokenStatEnabled = boolValue
		case "DrawingEnabled":
			common.DrawingEnabled = boolValue
		case "TaskEnabled":
			common.TaskEnabled = boolValue
		case "DataExportEnabled":
			common.DataExportEnabled = boolValue
		case "DefaultCollapseSidebar":
			common.DefaultCollapseSidebar = boolValue
		case "MjNotifyEnabled":
			setting.MjNotifyEnabled = boolValue
		case "MjAccountFilterEnabled":
			setting.MjAccountFilterEnabled = boolValue
		case "MjModeClearEnabled":
			setting.MjModeClearEnabled = boolValue
		case "MjForwardUrlEnabled":
			setting.MjForwardUrlEnabled = boolValue
		case "MjActionCheckSuccessEnabled":
			setting.MjActionCheckSuccessEnabled = boolValue
		case "CheckSensitiveEnabled":
			setting.CheckSensitiveEnabled = boolValue
		case "ModerationEnabled":
			setting.ModerationEnabled = boolValue
		case "ModerationPassThroughEnabled":
			setting.ModerationPassThroughEnabled = boolValue
		case "DemoSiteEnabled":
			operation_setting.DemoSiteEnabled = boolValue
		case "SelfUseModeEnabled":
			operation_setting.SelfUseModeEnabled = boolValue
		case "ModelsAPIRequireKey":
			operation_setting.ModelsAPIRequireKey = boolValue
		case "CheckSensitiveOnPromptEnabled":
			setting.CheckSensitiveOnPromptEnabled = boolValue
		case "ModelRequestRateLimitEnabled":
			setting.ModelRequestRateLimitEnabled = boolValue
		case "StopOnSensitiveEnabled":
			setting.StopOnSensitiveEnabled = boolValue
		case "SMTPSSLEnabled":
			common.SMTPSSLEnabled = boolValue
		case "SMTPStartTLSEnabled":
			common.SMTPStartTLSEnabled = boolValue
		case "SMTPInsecureSkipVerify":
			common.SMTPInsecureSkipVerify = boolValue
		case "SMTPForceAuthLogin":
			common.SMTPForceAuthLogin = boolValue
		case "WorkerAllowHttpImageRequestEnabled":
			system_setting.WorkerAllowHttpImageRequestEnabled = boolValue
		case "DefaultUseAutoGroup":
			setting.DefaultUseAutoGroup = boolValue
		case "ExposeRatioEnabled":
			ratio_setting.SetExposeRatioEnabled(boolValue)
		case "HideHeaderSiteName":
			common.HideHeaderSiteName = boolValue
		}
	}
	switch key {
	case "EmailDomainWhitelist":
		common.EmailDomainWhitelist = strings.Split(value, ",")
	case "SMTPServer":
		common.SMTPServer = value
	case "SMTPPort":
		intValue, _ := strconv.Atoi(value)
		common.SMTPPort = intValue
	case "SMTPAccount":
		common.SMTPAccount = value
	case "SMTPFrom":
		common.SMTPFrom = value
	case "SMTPToken":
		common.SMTPToken = value
	case "ServerAddress":
		system_setting.ServerAddress = value
	case "WorkerUrl":
		system_setting.WorkerUrl = value
	case "WorkerValidKey":
		system_setting.WorkerValidKey = value
	case "PayAddress":
		operation_setting.PayAddress = value
	case "Chats":
		err = setting.UpdateChatsByJsonString(value)
	case "AutoGroups":
		err = setting.UpdateAutoGroupsByJsonString(value)
	case "MaxTokenAutoGroups":
		err = setting.UpdateMaxTokenAutoGroups(value)
	case "CustomCallbackAddress":
		operation_setting.CustomCallbackAddress = value
	case "EpayId":
		operation_setting.EpayId = value
	case "EpayKey":
		operation_setting.EpayKey = value
	case "Price":
		operation_setting.Price, _ = strconv.ParseFloat(value, 64)
	case "USDExchangeRate":
		operation_setting.USDExchangeRate, _ = strconv.ParseFloat(value, 64)
	case "MinTopUp":
		operation_setting.MinTopUp, _ = strconv.Atoi(value)
	case "StripeApiSecret":
		setting.StripeApiSecret = value
	case "StripeWebhookSecret":
		setting.StripeWebhookSecret = value
	case "StripePriceId":
		setting.StripePriceId = value
	case "StripeUnitPrice":
		setting.StripeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "StripeMinTopUp":
		setting.StripeMinTopUp, _ = strconv.Atoi(value)
	case "StripePromotionCodesEnabled":
		setting.StripePromotionCodesEnabled = value == "true"
	case "CreemApiKey":
		setting.CreemApiKey = value
	case "CreemProducts":
		setting.CreemProducts = value
	case "CreemTestMode":
		setting.CreemTestMode = value == "true"
	case "CreemWebhookSecret":
		setting.CreemWebhookSecret = value
	case "WaffoEnabled":
		setting.WaffoEnabled = value == "true"
	case "WaffoApiKey":
		setting.WaffoApiKey = value
	case "WaffoPrivateKey":
		setting.WaffoPrivateKey = value
	case "WaffoPublicCert":
		setting.WaffoPublicCert = value
	case "WaffoSandboxPublicCert":
		setting.WaffoSandboxPublicCert = value
	case "WaffoSandboxApiKey":
		setting.WaffoSandboxApiKey = value
	case "WaffoSandboxPrivateKey":
		setting.WaffoSandboxPrivateKey = value
	case "WaffoSandbox":
		setting.WaffoSandbox = value == "true"
	case "WaffoMerchantId":
		setting.WaffoMerchantId = value
	case "WaffoNotifyUrl":
		setting.WaffoNotifyUrl = value
	case "WaffoReturnUrl":
		setting.WaffoReturnUrl = value
	case "WaffoSubscriptionReturnUrl":
		setting.WaffoSubscriptionReturnUrl = value
	case "WaffoCurrency":
		setting.WaffoCurrency = value
	case "WaffoUnitPrice":
		setting.WaffoUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoMinTopUp":
		setting.WaffoMinTopUp, _ = strconv.Atoi(value)
	case "WaffoPancakeMerchantID":
		setting.WaffoPancakeMerchantID = value
	case "WaffoPancakePrivateKey":
		setting.WaffoPancakePrivateKey = value
	case "WaffoPancakeReturnURL":
		setting.WaffoPancakeReturnURL = value
	case "WaffoPancakeStoreID":
		setting.WaffoPancakeStoreID = value
	case "WaffoPancakeProductID":
		setting.WaffoPancakeProductID = value
	case "WaffoPancakeUnitPrice":
		setting.WaffoPancakeUnitPrice, _ = strconv.ParseFloat(value, 64)
	case "WaffoPancakeMinTopUp":
		setting.WaffoPancakeMinTopUp, _ = strconv.Atoi(value)
	case "ShopierApiKey":
		setting.ShopierApiKey = value
	case "ShopierApiSecret":
		setting.ShopierApiSecret = value
	case "ShopierWebsiteIndex":
		setting.ShopierWebsiteIndex = value
	case "PayTRMerchantId":
		setting.PayTRMerchantId = value
	case "PayTRMerchantKey":
		setting.PayTRMerchantKey = value
	case "PayTRMerchantSalt":
		setting.PayTRMerchantSalt = value
	case "PayTRTestMode":
		setting.PayTRTestMode = value == "true"
	case "PayPalClientId":
		setting.PayPalClientId = value
	case "PayPalClientSecret":
		setting.PayPalClientSecret = value
	case "PayPalMode":
		setting.PayPalMode = value
	case "IyzicoApiKey":
		setting.IyzicoApiKey = value
	case "IyzicoSecretKey":
		setting.IyzicoSecretKey = value
	case "IyzicoBaseUrl":
		setting.IyzicoBaseUrl = value
	case "ShopifyStoreDomain":
		setting.ShopifyStoreDomain = value
	case "ShopifyAccessToken":
		setting.ShopifyAccessToken = value
	case "ShopifyWebhookSecret":
		setting.ShopifyWebhookSecret = value
	case "TopupGroupRatio":
		err = common.UpdateTopupGroupRatioByJSONString(value)
	case "GitHubClientId":
		common.GitHubClientId = value
	case "GitHubClientSecret":
		common.GitHubClientSecret = value
	case "LinuxDOClientId":
		common.LinuxDOClientId = value
	case "LinuxDOClientSecret":
		common.LinuxDOClientSecret = value
	case "LinuxDOMinimumTrustLevel":
		common.LinuxDOMinimumTrustLevel, _ = strconv.Atoi(value)
	case "Footer":
		common.Footer = value
	case "SystemName":
		common.SystemName = value
	case "Logo":
		common.Logo = value
	case "LogoDark":
		common.LogoDark = value
	case "Favicon":
		common.Favicon = value
	case "HeaderLogoHeight":
		if intVal, err := strconv.Atoi(value); err == nil && intVal > 0 {
			common.HeaderLogoHeight = intVal
		}
	case "WeChatServerAddress":
		common.WeChatServerAddress = value
	case "WeChatServerToken":
		common.WeChatServerToken = value
	case "WeChatAccountQRCodeImageURL":
		common.WeChatAccountQRCodeImageURL = value
	case "TelegramBotToken":
		common.TelegramBotToken = value
	case "TelegramBotName":
		common.TelegramBotName = value
	case "TurnstileSiteKey":
		common.TurnstileSiteKey = value
	case "TurnstileSecretKey":
		common.TurnstileSecretKey = value
	case "CaptchaType":
		switch value {
		case common.CaptchaTypeOff, common.CaptchaTypeTurnstile, common.CaptchaTypeRecaptcha,
			common.CaptchaTypeHCaptcha, common.CaptchaTypeImage, common.CaptchaTypeAltcha, common.CaptchaTypeMTCaptcha:
			common.CaptchaType = value
		default:
			common.CaptchaType = ""
		}
	case "RecaptchaSiteKey":
		common.RecaptchaSiteKey = value
	case "RecaptchaSecretKey":
		common.RecaptchaSecretKey = value
	case "HCaptchaSiteKey":
		common.HCaptchaSiteKey = value
	case "HCaptchaSecretKey":
		common.HCaptchaSecretKey = value
	case "AltchaHMACKey":
		common.AltchaHMACKey = value
	case "MTCaptchaSiteKey":
		common.MTCaptchaSiteKey = value
	case "MTCaptchaPrivateKey":
		common.MTCaptchaPrivateKey = value
	case "QuotaForNewUser":
		common.QuotaForNewUser, _ = strconv.Atoi(value)
	case "QuotaForInviter":
		common.QuotaForInviter, _ = strconv.Atoi(value)
	case "QuotaForInvitee":
		common.QuotaForInvitee, _ = strconv.Atoi(value)
	case "QuotaRemindThreshold":
		common.QuotaRemindThreshold, _ = strconv.Atoi(value)
	case "PreConsumedQuota":
		common.PreConsumedQuota, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitCount":
		setting.ModelRequestRateLimitCount, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitDurationMinutes":
		setting.ModelRequestRateLimitDurationMinutes, _ = strconv.Atoi(value)
	case "ModelRequestRateLimitSuccessCount":
		setting.ModelRequestRateLimitSuccessCount, _ = strconv.Atoi(value)
	case "ModelRequestConcurrencyGroup":
		err = setting.UpdateModelRequestConcurrencyGroup(value)
	case "ModelRequestConcurrency":
		err = setting.UpdateModelRequestConcurrency(value)
	case "ModelRequestRateLimitGroup":
		err = setting.UpdateModelRequestRateLimitGroupByJSONString(value)
	case "ModelWindowRules":
		err = setting.SetModelWindows(value)
	case "RetryTimes":
		common.RetryTimes, _ = strconv.Atoi(value)
	case "DataExportInterval":
		common.DataExportInterval, _ = strconv.Atoi(value)
	case "DataExportDefaultTime":
		common.DataExportDefaultTime = value
	case "ModelRatio":
		err = ratio_setting.UpdateModelRatioByJSONString(value)
	case "GroupRatio":
		err = ratio_setting.UpdateGroupRatioByJSONString(value)
	case "GroupGroupRatio":
		err = ratio_setting.UpdateGroupGroupRatioByJSONString(value)
	case "UserUsableGroups":
		err = setting.UpdateUserUsableGroupsByJSONString(value)
	case "CompletionRatio":
		err = ratio_setting.UpdateCompletionRatioByJSONString(value)
	case "ModelPrice":
		err = ratio_setting.UpdateModelPriceByJSONString(value)
	case "CacheRatio":
		err = ratio_setting.UpdateCacheRatioByJSONString(value)
	case "CreateCacheRatio":
		err = ratio_setting.UpdateCreateCacheRatioByJSONString(value)
	case "ImageRatio":
		err = ratio_setting.UpdateImageRatioByJSONString(value)
	case "AudioRatio":
		err = ratio_setting.UpdateAudioRatioByJSONString(value)
	case "AudioCompletionRatio":
		err = ratio_setting.UpdateAudioCompletionRatioByJSONString(value)
	case "TopUpLink":
		common.TopUpLink = value
	//case "ChatLink":
	//	common.ChatLink = value
	//case "ChatLink2":
	//	common.ChatLink2 = value
	case "ChannelDisableThreshold":
		common.ChannelDisableThreshold, _ = strconv.ParseFloat(value, 64)
	case "QuotaPerUnit":
		common.QuotaPerUnit, _ = strconv.ParseFloat(value, 64)
	case "SensitiveWords":
		setting.SensitiveWordsFromString(value)
	case "ModerationModels":
		setting.ModerationModelsFromString(value)
	case "ModerationExemptModels":
		var models []string
		if err = common.UnmarshalJsonStr(value, &models); err == nil {
			setting.ModerationExemptModels = models
		}
	case "ModerationExemptGroups":
		var groups []string
		if err = common.UnmarshalJsonStr(value, &groups); err == nil {
			setting.ModerationExemptGroups = groups
		}
	case "ModerationExemptUsers":
		var users []int
		if err = common.UnmarshalJsonStr(value, &users); err == nil {
			setting.ModerationExemptUsers = users
		}
	case "SensitiveExemptModels":
		var models []string
		if err = common.UnmarshalJsonStr(value, &models); err == nil {
			setting.SensitiveExemptModels = models
		}
	case "SensitiveExemptGroups":
		var groups []string
		if err = common.UnmarshalJsonStr(value, &groups); err == nil {
			setting.SensitiveExemptGroups = groups
		}
	case "SensitiveExemptUsers":
		var users []int
		if err = common.UnmarshalJsonStr(value, &users); err == nil {
			setting.SensitiveExemptUsers = users
		}
	case "AutomaticDisableKeywords":
		operation_setting.AutomaticDisableKeywordsFromString(value)
	case "AutomaticDisableStatusCodes":
		err = operation_setting.AutomaticDisableStatusCodesFromString(value)
	case "AutomaticRetryStatusCodes":
		err = operation_setting.AutomaticRetryStatusCodesFromString(value)
	case "StreamCacheQueueLength":
		setting.StreamCacheQueueLength, _ = strconv.Atoi(value)
	case "PayMethods":
		err = operation_setting.UpdatePayMethodsByJsonString(value)
	case "WaffoPayMethods":
		// WaffoPayMethods is read directly from OptionMap via setting.GetWaffoPayMethods().
		// The value is already stored in OptionMap at the top of this function (line: common.OptionMap[key] = value).
		// No additional in-memory variable to update.
	}
	return err
}

// handleConfigUpdate 处理分层配置更新，返回是否已处理
func handleConfigUpdate(key, value string) bool {
	if key == operation_setting.ToolPriceOptionKey {
		operation_setting.LoadToolPricesFromJSONString(value)
		return true
	}

	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
		return false // 不是分层配置
	}

	configName := parts[0]
	configKey := parts[1]

	// 获取配置对象
	cfg := config.GlobalConfig.Get(configName)
	if cfg == nil {
		return false // 未注册的配置
	}

	// 更新配置
	configMap := map[string]string{
		configKey: value,
	}
	config.UpdateConfigFromMap(cfg, configMap)

	// 特定配置的后处理
	if configName == "performance_setting" {
		performance_setting.UpdateAndSync()
	} else if configName == "billing_setting" {
		InvalidatePricingCache()
		ratio_setting.InvalidateExposedDataCache()
	}

	return true // 已处理
}

func IsBillingRequestsEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["EnableBillingRequests"] != "false"
}

func IsBillingTokensEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["EnableBillingTokens"] != "false"
}

func IsBillingSubscriptionEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["EnableBillingSubscription"] != "false"
}

func IsBillingWalletEnabled() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return common.OptionMap["EnableBillingWallet"] != "false"
}

func IsModelAllowedInPool(pool string, modelName string) bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()

	var modeKey, modelsKey string
	switch pool {
	case "requests":
		modeKey = "BillingPoolModelFilterModeRequests"
		modelsKey = "BillingPoolModelsRequests"
	case "tokens":
		modeKey = "BillingPoolModelFilterModeTokens"
		modelsKey = "BillingPoolModelsTokens"
	case "subscription":
		modeKey = "BillingPoolModelFilterModeSubscription"
		modelsKey = "BillingPoolModelsSubscription"
	case "wallet":
		modeKey = "BillingPoolModelFilterModeWallet"
		modelsKey = "BillingPoolModelsWallet"
	default:
		return true
	}

	mode := common.OptionMap[modeKey]
	if mode == "" || mode == "none" {
		return true
	}

	modelsStr := common.OptionMap[modelsKey]
	models := strings.Split(modelsStr, ",")
	trimmedModel := strings.TrimSpace(modelName)
	found := false
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m != "" && (m == trimmedModel || strings.EqualFold(m, trimmedModel)) {
			found = true
			break
		}
	}

	if mode == "whitelist" {
		return found
	}
	if mode == "blacklist" {
		return !found
	}
	return true
}
