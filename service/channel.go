package service

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// isAnonymousPoolChannelType reports whether the channel is an anonymous,
// keyless lane that rides the proxy pool (OpenCode, Kilo Code, OHVCloud).
// These lanes have no account to protect: an upstream 429 means the
// per-route anonymous quota is exhausted - the proxy pool exists exactly
// for that and rotates exits per request. Auto-disabling the whole channel
// on a single 429 would take the lane offline for every user while 65k
// proxies sit idle, which is the opposite of the point.
func isAnonymousPoolChannelType(channelType int) bool {
	return channelType == constant.ChannelTypeOpenCode ||
		channelType == constant.ChannelTypeKiloCodeAnon ||
		channelType == constant.ChannelTypeOHVCloudAnon
}

func formatNotifyType(channelId int, status int) string {
	return fmt.Sprintf("%s_%d_%d", dto.NotifyTypeChannelUpdate, channelId, status)
}

// disable & notify
func DisableChannel(channelError types.ChannelError, reason string) {
	common.SysLog(fmt.Sprintf("通道「%s」（#%d）发生错误，准备禁用，原因：%s", channelError.ChannelName, channelError.ChannelId, common.LocalLogPreview(reason)))

	// 检查是否启用自动禁用功能
	if !channelError.AutoBan {
		common.SysLog(fmt.Sprintf("通道「%s」（#%d）未启用自动禁用功能，跳过禁用操作", channelError.ChannelName, channelError.ChannelId))
		return
	}

	success := model.UpdateChannelStatus(channelError.ChannelId, channelError.UsingKey, common.ChannelStatusAutoDisabled, reason)
	if success {
		common.OptionMapRWMutex.RLock()
		lang := strings.TrimSpace(common.OptionMap["DefaultLanguage"])
		common.OptionMapRWMutex.RUnlock()
		if lang == "" {
			lang = "en"
		}
		subject, body := RenderEmail("channel_disabled", lang, map[string]string{
			"channel_name": channelError.ChannelName,
			"channel_id":   strconv.Itoa(channelError.ChannelId),
			"reason":       reason,
			"time":         time.Now().Format("2006-01-02 15:04:05 MST"),
		})
		if strings.TrimSpace(subject) == "" {
			subject = fmt.Sprintf("Channel %s (#%d) disabled", channelError.ChannelName, channelError.ChannelId)
		}
		if strings.TrimSpace(body) == "" {
			body = fmt.Sprintf("Channel %s (#%d) was automatically disabled. Reason: %s", channelError.ChannelName, channelError.ChannelId, reason)
		}
		NotifyRootUser(formatNotifyType(channelError.ChannelId, common.ChannelStatusAutoDisabled), subject, body)
	}
}

func EnableChannel(channelId int, usingKey string, channelName string) {
	success := model.UpdateChannelStatus(channelId, usingKey, common.ChannelStatusEnabled, "")
	if success {
		subject := fmt.Sprintf("通道「%s」（#%d）已被启用", channelName, channelId)
		content := fmt.Sprintf("通道「%s」（#%d）已被启用", channelName, channelId)
		NotifyRootUser(formatNotifyType(channelId, common.ChannelStatusEnabled), subject, content)
	}
}

// ShouldDisableChannel mirrors the historical behavior for ordinary channels.
// For anonymous proxy-pool channels, upstream HTTP 429 never auto-disables
// the channel: the proxy pool rotates exits instead (see
// isAnonymousPoolChannelType). Call sites that know the channel pass its
// type; without it the legacy rule applies.
func ShouldDisableChannel(err *types.NewAPIError, channelTypes ...int) bool {
	if !common.AutomaticDisableChannelEnabled {
		return false
	}
	if err == nil {
		return false
	}
	if len(channelTypes) > 0 && isAnonymousPoolChannelType(channelTypes[0]) {
		if err.StatusCode == 429 {
			return false
		}
		// Anonymous lanes carry no account: keyword bans targeting account
		// exhaustion ("credit balance too low", "exceeded your current quota",
		// "sign up for free…") describe the free anonymous route, not a
		// broken channel. Never let them take the channel offline either -
		// the pool's per-proxy cooldowns are the correct protection.
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "quota") || strings.Contains(lower, "credit") || strings.Contains(lower, "sign up") ||
			strings.Contains(lower, "credit card") || strings.Contains(lower, "upgrade") {
			return false
		}
	}
	if types.IsChannelError(err) {
		return true
	}
	if types.IsSkipRetryError(err) {
		return false
	}
	if operation_setting.ShouldDisableByStatusCode(err.StatusCode) {
		return true
	}

	lowerMessage := strings.ToLower(err.Error())
	search, _ := AcSearch(lowerMessage, operation_setting.AutomaticDisableKeywords, true)
	return search
}

func ShouldEnableChannel(newAPIError *types.NewAPIError, status int) bool {
	if !common.AutomaticEnableChannelEnabled {
		return false
	}
	if newAPIError != nil {
		return false
	}
	if status != common.ChannelStatusAutoDisabled {
		return false
	}
	return true
}
