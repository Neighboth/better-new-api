package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/service/discordbot"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/console_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

var completionRatioMetaOptionKeys = []string{
	"ModelPrice",
	"ModelRatio",
	"CompletionRatio",
	"CacheRatio",
	"CreateCacheRatio",
	"ImageRatio",
	"AudioRatio",
	"AudioCompletionRatio",
}

const videoWatermarkConfigOptionKey = "video_storage_setting.watermark_config"

func cleanupVideoWatermarkAssets(previous operation_setting.VideoWatermarkConfig) {
	if err := service.CleanupUnusedVideoWatermarkAssets(
		previous,
		operation_setting.GetVideoWatermarkConfig(),
	); err != nil {
		common.SysError("video watermark asset cleanup failed: " + err.Error())
	}
}

func isPaymentComplianceOptionKey(key string) bool {
	return strings.HasPrefix(key, "payment_setting.compliance_")
}

var patRestrictedSecurityOptionKeys = map[string]bool{
	"AltchaHMACKey":            true,
	"CaptchaType":              true,
	"CaptchaFallbackEnabled":   true,
	"TurnstileCheckEnabled":    true,
	"TurnstileSiteKey":         true,
	"TurnstileSecretKey":       true,
	"RecaptchaSiteKey":         true,
	"RecaptchaSecretKey":       true,
	"HCaptchaSiteKey":          true,
	"HCaptchaSecretKey":        true,
	"MTCaptchaSiteKey":         true,
	"MTCaptchaPrivateKey":      true,
	"EmailVerificationEnabled": true,
	"RegisterEnabled":          true,
	"PasswordRegisterEnabled":  true,
	"PasswordLoginEnabled":     true,
	"MaintenanceModeEnabled":   true,
	"MaintenanceModeMessage":   true,
	"MaintenanceModeETA":       true,
	"ServerAddress":            true,
}

func validatePlaygroundSandboxLimits(updates map[string]string) error {
	cur := operation_setting.GetPlaygroundSetting()
	if raw, ok := updates["playground_setting.code_exec_source_ip_pool"]; ok {
		prefixes, err := operation_setting.ParseSandboxIPPool(raw)
		if err != nil {
			return err
		}
		useServer := cur.CodeExecUseServerIP
		if mode, changed := updates["playground_setting.code_exec_use_server_ip"]; changed {
			useServer = mode == "true"
		}
		if !useServer && len(prefixes) == 0 {
			return fmt.Errorf("configure assigned sandbox source IPs before disabling server IP mode")
		}
	}
	if raw, ok := updates["playground_setting.code_exec_use_server_ip"]; ok {
		if raw != "true" && raw != "false" {
			return fmt.Errorf("sandbox source IP mode must be true or false")
		}
		if raw == "false" {
			pool, exists := updates["playground_setting.code_exec_source_ip_pool"]
			if !exists {
				pool = operation_setting.GetPlaygroundSetting().CodeExecSourceIPPool
			}
			prefixes, err := operation_setting.ParseSandboxIPPool(pool)
			if err != nil || len(prefixes) == 0 {
				return fmt.Errorf("configure assigned sandbox source IPs before disabling server IP mode")
			}
		}
	}
	for _, bandwidth := range []struct {
		prefix string
		value  int
		unit   string
	}{
		{"playground_setting.code_exec_upload_bandwidth_", cur.CodeExecUploadBandwidthValue, cur.CodeExecUploadBandwidthUnit},
		{"playground_setting.code_exec_download_bandwidth_", cur.CodeExecDownloadBandwidthValue, cur.CodeExecDownloadBandwidthUnit},
	} {
		rawValue, valueTouched := updates[bandwidth.prefix+"value"]
		unit, unitTouched := updates[bandwidth.prefix+"unit"]
		if !valueTouched && !unitTouched {
			continue
		}
		value := bandwidth.value
		if valueTouched {
			var err error
			value, err = strconv.Atoi(strings.TrimSpace(rawValue))
			if err != nil {
				return fmt.Errorf("sandbox bandwidth must be a valid integer")
			}
		}
		if !unitTouched {
			unit = bandwidth.unit
		}
		if _, err := operation_setting.SandboxBandwidthBytesPerSecond(value, unit); err != nil {
			return err
		}
	}
	keys := []string{
		"playground_setting.code_exec_per_container_swap_mb",
		"playground_setting.code_exec_per_container_ram_mb",
		"playground_setting.code_exec_per_container_storage_mb",
		"playground_setting.code_exec_per_container_cpu_percent",
		"playground_setting.code_exec_global_max_ram_mb",
		"playground_setting.code_exec_global_max_storage_mb",
		"playground_setting.code_exec_global_max_cpu_percent",
	}
	touched := false
	for _, k := range keys {
		if _, ok := updates[k]; ok {
			touched = true
			break
		}
	}
	if !touched {
		return nil
	}

	perSwap := cur.CodeExecPerContainerSwapMB
	perRAM := cur.CodeExecPerContainerRAMMB
	perStorage := cur.CodeExecPerContainerStorageMB
	perCPU := cur.CodeExecPerContainerCPUPercent
	globalRAM := cur.CodeExecGlobalMaxRAMMB
	globalStorage := cur.CodeExecGlobalMaxStorageMB
	globalCPU := cur.CodeExecGlobalMaxCPUPercent

	parseField := func(key, label string, minVal, maxVal int, dst *int) error {
		raw, ok := updates[key]
		if !ok {
			return nil
		}
		v, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("%s must be a valid integer", label)
		}
		if v < minVal || v > maxVal {
			return fmt.Errorf("%s must be between %d and %d", label, minVal, maxVal)
		}
		*dst = v
		return nil
	}

	if err := parseField("playground_setting.code_exec_per_container_swap_mb", "Swap Limit per Container (MB)", 0, 65536, &perSwap); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_per_container_ram_mb", "RAM Limit per Container (MB)", 32, 65536, &perRAM); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_global_max_ram_mb", "Global Max RAM (MB)", 128, 262144, &globalRAM); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_per_container_storage_mb", "Storage Limit per Container (MB)", 16, 102400, &perStorage); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_global_max_storage_mb", "Global Max Storage (MB)", 128, 1048576, &globalStorage); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_per_container_cpu_percent", "CPU Limit per Container (%)", 5, 6400, &perCPU); err != nil {
		return err
	}
	if err := parseField("playground_setting.code_exec_global_max_cpu_percent", "Global Max CPU (%)", 10, 6400, &globalCPU); err != nil {
		return err
	}

	if perRAM > globalRAM {
		return fmt.Errorf("RAM Limit per Container (%d MB) cannot exceed Global Max RAM (%d MB)", perRAM, globalRAM)
	}
	if perStorage > globalStorage {
		return fmt.Errorf("Storage Limit per Container (%d MB) cannot exceed Global Max Storage (%d MB)", perStorage, globalStorage)
	}
	if perCPU > globalCPU {
		return fmt.Errorf("CPU Limit per Container (%d%%) cannot exceed Global Max CPU (%d%%)", perCPU, globalCPU)
	}
	return nil
}

func isPositiveOptionValue(value string) bool {
	intValue, err := strconv.Atoi(strings.TrimSpace(value))
	if err == nil {
		return intValue > 0
	}
	floatValue, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return err == nil && floatValue > 0
}

func collectModelNamesFromOptionValue(raw string, modelNames map[string]struct{}) {
	if strings.TrimSpace(raw) == "" {
		return
	}

	var parsed map[string]any
	if err := common.UnmarshalJsonStr(raw, &parsed); err != nil {
		return
	}

	for modelName := range parsed {
		modelNames[modelName] = struct{}{}
	}
}

func buildCompletionRatioMetaValue(optionValues map[string]string) string {
	modelNames := make(map[string]struct{})
	for _, key := range completionRatioMetaOptionKeys {
		collectModelNamesFromOptionValue(optionValues[key], modelNames)
	}

	meta := make(map[string]ratio_setting.CompletionRatioInfo, len(modelNames))
	for modelName := range modelNames {
		meta[modelName] = ratio_setting.GetCompletionRatioInfo(modelName)
	}

	jsonBytes, err := common.Marshal(meta)
	if err != nil {
		return "{}"
	}
	return string(jsonBytes)
}

// Captcha site keys are public by design and must be available to configure
// the client widgets. Server-side verification keys stay redacted like other
// secrets, including on privileged settings reads.
var captchaSettingKeys = map[string]bool{
	"TurnstileSiteKey": true,
	"RecaptchaSiteKey": true,
	"HCaptchaSiteKey":  true,
	// The MTCaptcha site key is public (it ships in the page), the private
	// key stays hidden like every other secret. Without the site key in this
	// whitelist the settings page lost the value on every reload.
	"MTCaptchaSiteKey": true,
	// ModelsAPIRequireKey ends in "Key" but is not a credential: the admin
	// panel reads it to render the /v1/models switch. Without this whitelist
	// entry the page kept the hardcoded default and the switch never moved.
	"ModelsAPIRequireKey": true,
}

func GetOptions(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	if !authz.Can(userId, role, authz.SystemSettingRead) && !authz.Can(userId, role, authz.ModelRead) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege),
		})
		return
	}

	var options []*model.Option
	optionValues := make(map[string]string)
	common.OptionMapRWMutex.Lock()
	options = append(options, &model.Option{Key: "discord_bot.token_configured", Value: strconv.FormatBool(model.DiscordBotToken(common.OptionMap) != "")})
	for k, v := range common.OptionMap {
		if k == "theme.frontend" || k == "discord_bot.token" || k == "discord_bot.bot_token" || k == "discord_bot.token_configured" {
			continue
		}
		value := common.Interface2String(v)
		isSensitiveKey := (strings.HasSuffix(k, "Token") ||
			strings.HasSuffix(k, "Secret") ||
			strings.HasSuffix(k, "Key") ||
			strings.HasSuffix(k, "secret") ||
			strings.HasSuffix(k, "api_key")) &&
			!captchaSettingKeys[k]
		if isSensitiveKey {
			continue
		}
		options = append(options, &model.Option{
			Key:   k,
			Value: value,
		})
		for _, optionKey := range completionRatioMetaOptionKeys {
			if optionKey == k {
				optionValues[k] = value
				break
			}
		}
	}
	common.OptionMapRWMutex.Unlock()
	options = append(options, &model.Option{
		Key:   "CompletionRatioMeta",
		Value: buildCompletionRatioMetaValue(optionValues),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    options,
	})
}

type OptionUpdateRequest struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func UpdateOption(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")

	var option OptionUpdateRequest
	err := common.DecodeJson(c.Request.Body, &option)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "无效的参数",
		})
		return
	}

	if c.GetBool("use_access_token") && (patRestrictedSecurityOptionKeys[option.Key] || model.IsDiscordOption(option.Key) || model.IsModelAccessOption(option.Key)) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Personal access tokens cannot modify security or authentication settings. Please sign in through the dashboard.",
		})
		return
	}

	isModelPricingKey := false
	for _, k := range completionRatioMetaOptionKeys {
		if k == option.Key {
			isModelPricingKey = true
			break
		}
	}

	if role > 0 {
		if isModelPricingKey {
			if !authz.Can(userId, role, authz.ModelWrite) && !authz.Can(userId, role, authz.SystemSettingWrite) {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege),
				})
				return
			}
		} else {
			if !authz.Can(userId, role, authz.SystemSettingWrite) {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege),
				})
				return
			}
		}
	}
	switch option.Value.(type) {
	case bool:
		option.Value = common.Interface2String(option.Value.(bool))
	case float64:
		option.Value = common.Interface2String(option.Value.(float64))
	case int:
		option.Value = common.Interface2String(option.Value.(int))
	default:
		option.Value = fmt.Sprintf("%v", option.Value)
	}
	switch option.Key {
	case "QuotaForInviter", "QuotaForInvitee":
		if isPositiveOptionValue(option.Value.(string)) && !operation_setting.IsPaymentComplianceConfirmed() {
			common.ApiErrorI18n(c, i18n.MsgPaymentComplianceRequired)
			return
		}
	default:
		if isPaymentComplianceOptionKey(option.Key) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"code":    i18n.CodeComplianceFieldNotModifiable,
				"message": common.TranslateMessage(c, i18n.CodeComplianceFieldNotModifiable),
			})
			return
		}
	}
	switch option.Key {
	case "GitHubOAuthEnabled":
		if option.Value == "true" && common.GitHubClientId == "" {
			writeSettingValidationError(c, i18n.CodeOAuthGitHubConfigRequired)
			return
		}
	case "oidc.enabled":
		if option.Value == "true" && system_setting.GetOIDCSettings().ClientId == "" {
			writeSettingValidationError(c, i18n.CodeOAuthOIDCConfigRequired)
			return
		}
	case "LinuxDOOAuthEnabled":
		if option.Value == "true" && common.LinuxDOClientId == "" {
			writeSettingValidationError(c, i18n.CodeOAuthLinuxDOConfigRequired)
			return
		}
	case "EmailDomainRestrictionEnabled":
		if option.Value == "true" && len(common.EmailDomainWhitelist) == 0 {
			writeSettingValidationError(c, i18n.CodeEmailDomainRequired)
			return
		}
	case "WeChatAuthEnabled":
		if option.Value == "true" && common.WeChatServerAddress == "" {
			writeSettingValidationError(c, i18n.CodeOAuthWeChatConfigRequired)
			return
		}
	case "TurnstileCheckEnabled":
		if option.Value == "true" && common.TurnstileSiteKey == "" {
			writeSettingValidationError(c, i18n.CodeTurnstileConfigRequired)
			return
		}
	case "TelegramOAuthEnabled":
		if option.Value == "true" && common.TelegramBotToken == "" {
			writeSettingValidationError(c, i18n.CodeOAuthTelegramConfigRequired)
			return
		}
	case "theme.frontend":
		if option.Value != "default" {
			writeSettingValidationError(c, i18n.CodeThemeClassicRemoved)
			return
		}
	case "GroupRatio":
		err = ratio_setting.CheckGroupRatio(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "CustomNavItems":
		err = setting.ValidateCustomNavItems(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "gemini.safety_settings":
		err = model_setting.ValidateGeminiSafetySettings(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "claude.default_max_tokens":
		err = model_setting.ValidateClaudeDefaultMaxTokens(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case operation_setting.ToolPriceOptionKey:
		err = operation_setting.ValidateToolPricesJSON(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "ImageRatio":
		err = ratio_setting.UpdateImageRatioByJSONString(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "图片倍率设置失败: " + err.Error(),
			})
			return
		}
	case "AudioRatio":
		err = ratio_setting.UpdateAudioRatioByJSONString(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "音频倍率设置失败: " + err.Error(),
			})
			return
		}
	case "AudioCompletionRatio":
		err = ratio_setting.UpdateAudioCompletionRatioByJSONString(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "音频补全倍率设置失败: " + err.Error(),
			})
			return
		}
	case "CreateCacheRatio":
		err = ratio_setting.UpdateCreateCacheRatioByJSONString(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "缓存创建倍率设置失败: " + err.Error(),
			})
			return
		}
	case "ModelRequestConcurrency":
		err = setting.CheckModelRequestConcurrency(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
			return
		}
	case "ModelRequestConcurrencyGroup":
		err = setting.CheckModelRequestConcurrencyGroup(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
			return
		}
	case "ModelRequestRateLimitGroup":
		err = setting.CheckModelRequestRateLimitGroup(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "AutomaticDisableStatusCodes":
		_, err = operation_setting.ParseHTTPStatusCodeRanges(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "AutomaticRetryStatusCodes":
		_, err = operation_setting.ParseHTTPStatusCodeRanges(option.Value.(string))
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "console_setting.api_info":
		err = console_setting.ValidateConsoleSettings(option.Value.(string), "ApiInfo")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "console_setting.announcements":
		err = console_setting.ValidateConsoleSettings(option.Value.(string), "Announcements")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "console_setting.faq":
		err = console_setting.ValidateConsoleSettings(option.Value.(string), "FAQ")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "console_setting.uptime_kuma_groups":
		err = console_setting.ValidateConsoleSettings(option.Value.(string), "UptimeKumaGroups")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "CustomAds":
		CleanupUnusedAdImages(option.Value.(string))
	case "playground_setting.studio_discord_gate_models",
		"playground_setting.studio_discord_gate_regex",
		"playground_setting.studio_discord_gate_invite_url",
		"playground_setting.studio_discord_gate_guild_id":
		if vErr := validateModelAccessChanges(c.Request.Context(), map[string]string{option.Key: option.Value.(string)}); vErr != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": vErr.Error(),
			})
			return
		}
	case "playground_setting.code_exec_use_server_ip", "playground_setting.code_exec_source_ip_pool",
		"playground_setting.code_exec_per_container_swap_mb",
		"playground_setting.code_exec_per_container_ram_mb",
		"playground_setting.code_exec_per_container_storage_mb",
		"playground_setting.code_exec_per_container_cpu_percent",
		"playground_setting.code_exec_global_max_ram_mb",
		"playground_setting.code_exec_global_max_storage_mb",
		"playground_setting.code_exec_global_max_cpu_percent":
		if vErr := validatePlaygroundSandboxLimits(map[string]string{option.Key: option.Value.(string)}); vErr != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": vErr.Error(),
			})
			return
		}
	}
	var previousWatermarkConfig operation_setting.VideoWatermarkConfig
	updatesWatermarkConfig := option.Key == videoWatermarkConfigOptionKey
	if updatesWatermarkConfig {
		service.VideoWatermarkSaveMu.Lock()
		defer service.VideoWatermarkSaveMu.Unlock()
		if err := validateWatermarkConfigAssets(option.Value.(string)); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		previousWatermarkConfig = operation_setting.GetVideoWatermarkConfig()
	}
	err = model.UpdateOption(option.Key, option.Value.(string))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if updatesWatermarkConfig {
		cleanupVideoWatermarkAssets(previousWatermarkConfig)
	}
	if strings.HasPrefix(option.Key, "byog_setting.") {
		val := option.Value.(string) == "true"
		setting, err := model.GetByogSetting()
		if err == nil && setting != nil {
			setting.Enabled = val
			_ = model.UpdateByogSetting(setting)
		}
	}
	if model.IsDiscordOption(option.Key) {
		discordbot.ReconcileSettings()
	}
	// 出于安全考虑只记录被修改的配置项名称，不记录配置值（可能含密钥等敏感信息）。
	recordManageAudit(c, "option.update", map[string]interface{}{
		"key": option.Key,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

// OptionBulkUpdateRequest updates a whole settings card in one call.
//
// The settings pages used to fire one PUT per field, which left the section
// half saved when a single request failed (or when the page refetched the
// options between two requests). The bulk endpoint stores every key in one
// transaction, so a settings card is either saved completely or not at all.
type OptionBulkUpdateRequest struct {
	Options map[string]any `json:"options"`
}

func UpdateOptionsBulk(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	if role > 0 && !authz.Can(userId, role, authz.SystemSettingWrite) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": common.TranslateMessage(c, i18n.MsgAuthInsufficientPrivilege),
		})
		return
	}

	var request OptionBulkUpdateRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || len(request.Options) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "无效的参数",
		})
		return
	}

	values := make(map[string]string, len(request.Options))
	for key, raw := range request.Options {
		if c.GetBool("use_access_token") && (patRestrictedSecurityOptionKeys[key] || model.IsDiscordOption(key) || model.IsModelAccessOption(key)) {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Personal access tokens cannot modify security or authentication settings. Please sign in through the dashboard."})
			return
		}
		if key == "" {
			continue
		}
		if isPaymentComplianceOptionKey(key) {
			common.ApiErrorMsg(c, "合规确认字段不允许通过通用设置接口修改")
			return
		}
		values[key] = optionValueToString(raw)
	}
	if vErr := validateModelAccessChanges(c.Request.Context(), values); vErr != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": vErr.Error()})
		return
	}
	if vErr := validatePlaygroundSandboxLimits(values); vErr != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": vErr.Error(),
		})
		return
	}
	previousWatermarkConfig := operation_setting.VideoWatermarkConfig{}
	_, updatesWatermarkConfig := values[videoWatermarkConfigOptionKey]
	if updatesWatermarkConfig {
		service.VideoWatermarkSaveMu.Lock()
		defer service.VideoWatermarkSaveMu.Unlock()
		if err := validateWatermarkConfigAssets(values[videoWatermarkConfigOptionKey]); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		previousWatermarkConfig = operation_setting.GetVideoWatermarkConfig()
	}
	if err := model.UpdateOptionsBulk(values); err != nil {
		common.ApiError(c, err)
		return
	}
	if updatesWatermarkConfig {
		cleanupVideoWatermarkAssets(previousWatermarkConfig)
	}

	discordChanged := false
	for key := range values {
		if strings.HasPrefix(key, "byog_setting.") {
			val := values[key] == "true"
			if setting, err := model.GetByogSetting(); err == nil && setting != nil {
				setting.Enabled = val
				_ = model.UpdateByogSetting(setting)
			}
		}
		discordChanged = discordChanged || model.IsDiscordOption(key)
	}
	if discordChanged {
		discordbot.ReconcileSettings()
	}

	recordManageAudit(c, "option.update_bulk", map[string]interface{}{
		"count": len(values),
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func validateWatermarkConfigAssets(raw string) error {
	if err := operation_setting.ValidateVideoWatermarkConfig(raw); err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var cfg operation_setting.VideoWatermarkConfig
	if err := common.UnmarshalJsonStr(raw, &cfg); err != nil {
		return fmt.Errorf("invalid watermark configuration")
	}
	return service.ValidateVideoWatermarkAssets(cfg)
}

// optionValueToString mirrors the coercion of the single option endpoint so
// both endpoints store the same representation.
func optionValueToString(raw any) string {
	switch value := raw.(type) {
	case nil:
		return ""
	case bool:
		return common.Interface2String(value)
	case float64:
		return common.Interface2String(value)
	case int:
		return common.Interface2String(value)
	case string:
		return value
	default:
		return fmt.Sprintf("%v", value)
	}
}

func GetEmailDefaultTemplates(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    service.GetAllDefaultEmailTemplates(),
	})
}

// writeSettingValidationError responds with a stable code plus the localized
// message so the web UI can render the error in any interface language.
func writeSettingValidationError(c *gin.Context, code string) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"code":    code,
		"message": common.TranslateMessage(c, code),
	})
}
