package model

import (
	"fmt"
	"strings"

	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
)

type PricingChannel struct {
	Id           int      `json:"id"`
	Name         string   `json:"name"`
	Type         int      `json:"type"`
	Group        string   `json:"group"`
	InputPrice   float64  `json:"input_price"`
	OutputPrice  float64  `json:"output_price"`
	CachePrice   *float64 `json:"cache_price,omitempty"`
	ResponseTime int      `json:"response_time"`
	TPS          float64  `json:"tps,omitempty"`
	TTFT         float64  `json:"ttft,omitempty"`
	// Uptime is the measured uptime of the model over the last day.
	//
	// The field is a pointer so that "the model served nothing" and "every
	// request of the model failed" stay two different answers: an absent value
	// means that no request measured the model (the panel reads it as a hundred
	// percent, because no request failed) and a present zero means that the
	// requests of the window all failed.
	Uptime *float64 `json:"uptime,omitempty"`
	// UptimeHistory is the measured success rate of every hour of the last day,
	// oldest first. The values are percentages.
	//
	// The list holds one entry per hour of the window and the entry of an hour
	// without requests is nil: the position of an entry is the hour of that
	// entry, so dropping the silent hours would move the traffic of the day to
	// the right of the strip and report an old incident as a recent one.
	UptimeHistory []*float64 `json:"uptime_history,omitempty"`
}

type Pricing struct {
	ID                         int                     `json:"id,omitempty"`
	VideoSecondPrices          map[string]float64      `json:"video_second_prices,omitempty"`
	ModelName                  string                  `json:"model_name"`
	DisplayName                string                  `json:"display_name,omitempty"`
	Tagline                    string                  `json:"tagline,omitempty"`
	PropertyBoxes              string                  `json:"property_boxes,omitempty"`
	Localizations              string                  `json:"localizations,omitempty"`
	Channels                   []PricingChannel        `json:"channels,omitempty"`
	Description                string                  `json:"description,omitempty"`
	Icon                       string                  `json:"icon,omitempty"`
	Tags                       string                  `json:"tags,omitempty"`
	VendorID                   int                     `json:"vendor_id,omitempty"`
	QuotaType                  int                     `json:"quota_type"`
	ModelRatio                 float64                 `json:"model_ratio"`
	ModelPrice                 float64                 `json:"model_price"`
	OwnerBy                    string                  `json:"owner_by"`
	CompletionRatio            float64                 `json:"completion_ratio"`
	CacheRatio                 *float64                `json:"cache_ratio,omitempty"`
	CreateCacheRatio           *float64                `json:"create_cache_ratio,omitempty"`
	ImageRatio                 *float64                `json:"image_ratio,omitempty"`
	AudioRatio                 *float64                `json:"audio_ratio,omitempty"`
	AudioCompletionRatio       *float64                `json:"audio_completion_ratio,omitempty"`
	EnableGroup                []string                `json:"enable_groups"`
	SupportedEndpointTypes     []constant.EndpointType `json:"supported_endpoint_types"`
	BillingMode                string                  `json:"billing_mode,omitempty"`
	BillingExpr                string                  `json:"billing_expr,omitempty"`
	PricingVersion             string                  `json:"pricing_version,omitempty"`
	IsPinned                   bool                    `json:"is_pinned"`
	PinOrder                   int                     `json:"pin_order"`
	PinColor                   string                  `json:"pin_color,omitempty"`
	AnnouncementBar            string                  `json:"announcement_bar,omitempty"`
	ArtificialAnalysisID       string                  `json:"artificial_analysis_id,omitempty"`
	ArtificialAnalysisDisabled bool                    `json:"artificial_analysis_disabled"`
	InputModalities            []string                `json:"input_modalities,omitempty"`
	OutputModalities           []string                `json:"output_modalities,omitempty"`
	OfficialStatusProvider     string                  `json:"official_status_provider,omitempty"`
	OfficialStatusComponent    string                  `json:"official_status_component,omitempty"`
	// Empty explicitly disables the action; clients must not guess from modalities.
	TryTarget string `json:"try_target"`
	Anonymous bool   `json:"anonymous,omitempty"`
	// AutoModel marks the virtual "auto" model of the Auto Model feature. It
	// has no price of its own: the request is routed to a real model and billed
	// as that model, so the square shows it without a price.
	AutoModel bool `json:"auto_model,omitempty"`
	// AgentOnly marks models served exclusively by channels restricted to
	// coding agent / CLI clients. Such models are not reachable from regular
	// SDKs or browsers.
	AgentOnly bool `json:"agent_only,omitempty"`
}

type PricingVendor struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

var (
	pricingMap           []Pricing
	vendorsList          []PricingVendor
	supportedEndpointMap map[string]common.EndpointInfo
	lastGetPricingTime   time.Time
	updatePricingLock    sync.Mutex

	// 缓存映射：模型名 -> 启用分组 / 计费类型
	modelEnableGroups     = make(map[string][]string)
	modelQuotaTypeMap     = make(map[string]int)
	modelEnableGroupsLock = sync.RWMutex{}
)

var (
	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	modelSupportEndpointsLock = sync.RWMutex{}
)

func GetPricing() []Pricing {
	if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
		updatePricingLock.Lock()
		defer updatePricingLock.Unlock()
		// Double check after acquiring the lock
		if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
			modelSupportEndpointsLock.Lock()
			defer modelSupportEndpointsLock.Unlock()
			updatePricing()
		}
	}
	return pricingMap
}

func InvalidatePricingCache() {
	updatePricingLock.Lock()
	defer updatePricingLock.Unlock()

	pricingMap = nil
	vendorsList = nil
	lastGetPricingTime = time.Time{}
}

// GetVendors 返回当前定价接口使用到的供应商信息
func GetVendors() []PricingVendor {
	if time.Since(lastGetPricingTime) > time.Minute*1 || len(pricingMap) == 0 {
		// 保证先刷新一次
		GetPricing()
	}
	return vendorsList
}

func GetModelSupportEndpointTypes(model string) []constant.EndpointType {
	if model == "" {
		return make([]constant.EndpointType, 0)
	}
	modelSupportEndpointsLock.RLock()
	defer modelSupportEndpointsLock.RUnlock()
	if endpoints, ok := modelSupportEndpointTypes[model]; ok {
		return endpoints
	}
	return make([]constant.EndpointType, 0)
}

func getPricingEndpointTypesForAbility(ability AbilityWithChannel, advancedCustomConfigs map[int]*dto.AdvancedCustomConfig) []constant.EndpointType {
	if ability.ChannelType != constant.ChannelTypeAdvancedCustom {
		return common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
	}
	if config := advancedCustomConfigs[ability.ChannelId]; config != nil {
		return config.SupportedEndpointTypesForModel(ability.Model)
	}
	return common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
}

// loadPricingAdvancedCustomConfigs runs inside updatePricing while
// updatePricingLock is held, and nests channelSyncLock.RLock. This defines the
// global lock order updatePricingLock -> channelSyncLock: any code path holding
// channelSyncLock must release it before touching the pricing cache (see
// InitChannelCache / CacheUpdateChannel), otherwise it deadlocks.
// The returned configs are pointers shared with the channel cache; they are
// replaced wholesale on update and never mutated in place, so reading them after
// RUnlock is safe.
func loadPricingAdvancedCustomConfigs(enableAbilities []AbilityWithChannel) map[int]*dto.AdvancedCustomConfig {
	channelIDs := make([]int, 0)
	seen := make(map[int]struct{})
	for _, ability := range enableAbilities {
		if ability.ChannelType != constant.ChannelTypeAdvancedCustom {
			continue
		}
		if _, exists := seen[ability.ChannelId]; exists {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIDs = append(channelIDs, ability.ChannelId)
	}
	if len(channelIDs) == 0 {
		return nil
	}

	configs := make(map[int]*dto.AdvancedCustomConfig, len(channelIDs))
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		for _, channelID := range channelIDs {
			if config := channel2advancedCustomConfig[channelID]; config != nil {
				configs[channelID] = config
			}
		}
		return configs
	}

	for _, channelID := range channelIDs {
		channel, err := CacheGetChannel(channelID)
		if err != nil {
			common.SysLog(fmt.Sprintf("load advanced custom channel settings error: channel_id=%d, error=%v", channelID, err))
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			continue
		}
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			configs[channelID] = config
		}
	}
	return configs
}

func appendPricingEndpoint(endpoints []string, endpoint string) []string {
	if endpoint == "" || common.StringsContains(endpoints, endpoint) {
		return endpoints
	}
	return append(endpoints, endpoint)
}

func updatePricing() {
	//modelRatios := common.GetModelRatios()
	enableAbilities, err := GetAllEnableAbilityWithChannels()
	if err != nil {
		common.SysLog(fmt.Sprintf("GetAllEnableAbilityWithChannels error: %v", err))
		return
	}
	// 预加载模型元数据与供应商一次，避免循环查询
	var allMeta []Model
	_ = DB.Find(&allMeta).Error
	metaMap := make(map[string]*Model)
	prefixList := make([]*Model, 0)
	suffixList := make([]*Model, 0)
	containsList := make([]*Model, 0)
	for i := range allMeta {
		m := &allMeta[i]
		if m.NameRule == NameRuleExact {
			metaMap[m.ModelName] = m
		} else {
			switch m.NameRule {
			case NameRulePrefix:
				prefixList = append(prefixList, m)
			case NameRuleSuffix:
				suffixList = append(suffixList, m)
			case NameRuleContains:
				containsList = append(containsList, m)
			}
		}
	}

	// 将非精确规则模型匹配到 metaMap
	for _, m := range prefixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasPrefix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range suffixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasSuffix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range containsList {
		for _, pricingModel := range enableAbilities {
			if strings.Contains(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}

	// 预加载供应商
	var vendors []Vendor
	_ = DB.Find(&vendors).Error
	vendorMap := make(map[int]*Vendor)
	for i := range vendors {
		vendorMap[vendors[i].Id] = &vendors[i]
	}

	// 初始化默认供应商映射
	initDefaultVendorMapping(metaMap, vendorMap, enableAbilities)

	// 构建对前端友好的供应商列表
	vendorsList = make([]PricingVendor, 0, len(vendorMap))
	for _, v := range vendorMap {
		vendorsList = append(vendorsList, PricingVendor{
			ID:          v.Id,
			Name:        v.Name,
			Description: v.Description,
			Icon:        v.Icon,
		})
	}

	aliases := promptModelBackends()
	realAbilities := enableAbilities
	for name, backend := range aliases {
		for _, a := range realAbilities {
			if a.Model == backend {
				a.Model = name
				enableAbilities = append(enableAbilities, a)
			}
		}
	}
	modelGroupsMap := make(map[string]*types.Set[string])

	for _, ability := range enableAbilities {
		groups, ok := modelGroupsMap[ability.Model]
		if !ok {
			groups = types.NewSet[string]()
			modelGroupsMap[ability.Model] = groups
		}
		groups.Add(ability.Group)
	}

	agentOnlyModels := make(map[string]bool)
	nonAgentOnlyModels := make(map[string]bool)
	for _, ability := range enableAbilities {
		var channelSettings dto.ChannelSettings
		if strings.TrimSpace(ability.ChannelSetting) != "" {
			_ = common.Unmarshal([]byte(ability.ChannelSetting), &channelSettings)
		}
		if channelSettings.Capabilities != nil && channelSettings.Capabilities.AgentOnly {
			agentOnlyModels[ability.Model] = true
		} else {
			nonAgentOnlyModels[ability.Model] = true
		}
	}
	for agentModel := range nonAgentOnlyModels {
		delete(agentOnlyModels, agentModel)
	}

	//这里使用切片而不是Set，因为一个模型可能支持多个端点类型，并且第一个端点是优先使用端点
	modelSupportEndpointsStr := make(map[string][]string)
	advancedCustomConfigs := loadPricingAdvancedCustomConfigs(enableAbilities)

	// 先根据已有能力填充原生端点
	for _, ability := range enableAbilities {
		endpoints := modelSupportEndpointsStr[ability.Model]
		channelTypes := getPricingEndpointTypesForAbility(ability, advancedCustomConfigs)
		for _, channelType := range channelTypes {
			if !common.StringsContains(endpoints, string(channelType)) {
				endpoints = append(endpoints, string(channelType))
			}
		}
		modelSupportEndpointsStr[ability.Model] = endpoints
	}

	// 再补充模型自定义端点：若配置有效则追加到已有推断，不再裁剪渠道真实能力
	for modelName, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			endpoints := modelSupportEndpointsStr[modelName]
			for k, v := range raw {
				switch v.(type) {
				case string, map[string]interface{}:
					endpoints = appendPricingEndpoint(endpoints, k)
				}
			}
			if len(endpoints) > 0 {
				modelSupportEndpointsStr[modelName] = endpoints
			}
		}
	}

	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	for model, endpoints := range modelSupportEndpointsStr {
		supportedEndpoints := make([]constant.EndpointType, 0)
		for _, endpointStr := range endpoints {
			endpointType := constant.EndpointType(endpointStr)
			supportedEndpoints = append(supportedEndpoints, endpointType)
		}
		modelSupportEndpointTypes[model] = supportedEndpoints
	}

	// 构建全局 supportedEndpointMap（默认 + 自定义覆盖）
	supportedEndpointMap = make(map[string]common.EndpointInfo)
	// 1. 默认端点
	for _, endpoints := range modelSupportEndpointTypes {
		for _, et := range endpoints {
			if info, ok := common.GetDefaultEndpointInfo(et); ok {
				if _, exists := supportedEndpointMap[string(et)]; !exists {
					supportedEndpointMap[string(et)] = info
				}
			}
		}
	}
	// 2. 自定义端点（models 表）覆盖默认
	for _, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			for k, v := range raw {
				switch val := v.(type) {
				case string:
					supportedEndpointMap[k] = common.EndpointInfo{Path: val, Method: "POST"}
				case map[string]interface{}:
					ep := common.EndpointInfo{Method: "POST"}
					if p, ok := val["path"].(string); ok {
						ep.Path = p
					}
					if m, ok := val["method"].(string); ok {
						ep.Method = strings.ToUpper(m)
					}
					supportedEndpointMap[k] = ep
				default:
					// ignore unsupported types
				}
			}
		}
	}

	type channelAbilityRow struct {
		Model              string  `json:"model"`
		ChannelId          int     `json:"channel_id"`
		ChannelName        string  `json:"channel_name"`
		ChannelType        int     `json:"channel_type"`
		ResponseTime       int     `json:"response_time"`
		ModelRatioOverride *string `json:"model_ratio_override"`
		Group              string  `json:"group"`
		Status             int     `json:"status"`
	}
	var chRows []channelAbilityRow
	_ = DB.Table("abilities").
		Select("abilities.model as model, channels.id as channel_id, channels.name as channel_name, channels.type as channel_type, channels.response_time as response_time, channels.model_ratio_override as model_ratio_override, abilities."+commonGroupCol+" as "+commonGroupCol+", channels.status as status").
		Joins("JOIN channels ON abilities.channel_id = channels.id").
		Where("abilities.enabled = ? AND channels.status = ?", true, 1).
		Scan(&chRows).Error

	modelChannelsMap := make(map[string][]PricingChannel)

	for _, row := range chRows {
		// Every enabled channel appears on its own. Two channels with the
		// same name or the same type still appear separately: merging them
		// hides real differences such as base URL, price or uptime.
		multiplier := GetChannelModelPriceMultiplier(row.ModelRatioOverride, row.Model)

		baseModelPrice, hasPrice := ratio_setting.GetModelPrice(row.Model, false)
		var inPrice, outPrice float64
		var cPrice *float64

		if hasPrice {
			inPrice = baseModelPrice * multiplier
			outPrice = 0
		} else {
			baseRatio, _, _ := ratio_setting.GetModelRatio(row.Model)
			compRatio := ratio_setting.GetCompletionRatio(row.Model)
			inPrice = baseRatio * 2.0 * multiplier
			outPrice = baseRatio * 2.0 * compRatio * multiplier
			if cr, ok := ratio_setting.GetCacheRatio(row.Model); ok {
				cp := baseRatio * 2.0 * cr * multiplier
				cPrice = &cp
			}
		}

		// The speed of a channel is the time the channel needed to answer and
		// nothing else. A channel that never answered the probe carries no
		// value: an invented latency and an invented throughput are a promise
		// that the model does not keep.
		ttft := float64(row.ResponseTime) / 1000.0
		if ttft < 0 {
			ttft = 0
		}

		modelChannelsMap[row.Model] = append(modelChannelsMap[row.Model], PricingChannel{
			Id:           row.ChannelId,
			Name:         row.ChannelName,
			Type:         row.ChannelType,
			Group:        row.Group,
			InputPrice:   inPrice,
			OutputPrice:  outPrice,
			CachePrice:   cPrice,
			ResponseTime: row.ResponseTime,
			TTFT:         ttft,
		})
	}

	pricingMap = make([]Pricing, 0)
	for model, groups := range modelGroupsMap {
		pricing := Pricing{
			ModelName:              model,
			EnableGroup:            groups.Items(),
			SupportedEndpointTypes: modelSupportEndpointTypes[model],
			AgentOnly:              agentOnlyModels[model],
			Anonymous:              operation_setting.GetAnonymousAPISetting().AllowsModel(model),
		}

		// 补充模型元数据（描述、标签、供应商、状态、自定义展示）
		if meta, ok := metaMap[model]; ok {
			// 若模型被禁用(status!=1)，则直接跳过，不返回给前端
			if meta.Status != 1 {
				continue
			}
			pricing.ID = meta.Id
			pricing.DisplayName = meta.DisplayName
			pricing.Tagline = meta.Tagline
			pricing.PropertyBoxes = meta.PropertyBoxes
			pricing.Localizations = meta.Localizations
			pricing.Description = meta.Description
			pricing.Icon = meta.Icon
			pricing.Tags = meta.Tags
			pricing.VendorID = meta.VendorID
			pricing.IsPinned = meta.IsPinned
			pricing.PinOrder = meta.PinOrder
			pricing.PinColor = meta.PinColor
			pricing.AnnouncementBar = meta.AnnouncementBar
			pricing.ArtificialAnalysisID = meta.ArtificialAnalysisID
			pricing.ArtificialAnalysisDisabled = meta.ArtificialAnalysisDisabled
			pricing.InputModalities = meta.InputModalities
			pricing.OutputModalities = meta.OutputModalities
			pricing.VideoSecondPrices = meta.VideoSecondPrices
			pricing.OfficialStatusProvider = meta.OfficialStatusProvider
			pricing.OfficialStatusComponent = meta.OfficialStatusComponent
		}
		source := model
		if backend := aliases[model]; backend != "" && len(modelChannelsMap[backend]) > 0 {
			source = backend
		}
		if chs, ok := modelChannelsMap[source]; ok {
			pricing.Channels = chs
		} else {
			// Apply vendor assignment to the actual pricing output if it was added to metaMap later
			// by initDefaultVendorMapping but not re-extracted here because the outer loop
			// iterates over `modelGroupsMap` and `metaMap[model]` ok check only caught
			// models that were pre-fetched, but wait! metaMap IS updated by initDefaultVendorMapping
		}

		// Ensure we really catch it
		if meta, ok := metaMap[model]; ok && pricing.VendorID == 0 {
			pricing.VendorID = meta.VendorID
		}
		billingName := PromptModelBillingName(model)
		modelPrice, findPrice := ratio_setting.GetModelPrice(billingName, false)
		if findPrice {
			pricing.ModelPrice = modelPrice
			pricing.QuotaType = 1
		} else {
			modelRatio, _, _ := ratio_setting.GetModelRatio(billingName)
			pricing.ModelRatio = modelRatio
			pricing.CompletionRatio = ratio_setting.GetCompletionRatio(billingName)
			pricing.QuotaType = 0
		}
		if cacheRatio, ok := ratio_setting.GetCacheRatio(billingName); ok {
			pricing.CacheRatio = &cacheRatio
		}
		if createCacheRatio, ok := ratio_setting.GetCreateCacheRatio(billingName); ok {
			pricing.CreateCacheRatio = &createCacheRatio
		}
		if imageRatio, ok := ratio_setting.GetImageRatio(billingName); ok {
			pricing.ImageRatio = &imageRatio
		}
		if ratio_setting.ContainsAudioRatio(billingName) {
			audioRatio := ratio_setting.GetAudioRatio(billingName)
			pricing.AudioRatio = &audioRatio
		}
		if ratio_setting.ContainsAudioCompletionRatio(billingName) {
			audioCompletionRatio := ratio_setting.GetAudioCompletionRatio(billingName)
			pricing.AudioCompletionRatio = &audioCompletionRatio
		}
		if billingMode := billing_setting.GetBillingMode(billingName); billingMode == "tiered_expr" {
			if expr, ok := billing_setting.GetBillingExpr(billingName); ok && strings.TrimSpace(expr) != "" {
				pricing.BillingMode = billingMode
				pricing.BillingExpr = expr
			}
		} else if billingMode != "" && billingMode != billing_setting.BillingModeRatio {
			pricing.BillingMode = billingMode
		}
		pricingMap = append(pricingMap, pricing)
	}

	// 防止大更新后数据不通用
	if len(pricingMap) > 0 {
		pricingMap[0].PricingVersion = "5a90f2b86c08bd983a9a2e6d66c255f4eaef9c4bc934386d2b6ae84ef0ff1f1f"
	}

	// 刷新缓存映射，供高并发快速查询
	modelEnableGroupsLock.Lock()
	modelEnableGroups = make(map[string][]string)
	modelQuotaTypeMap = make(map[string]int)
	for _, p := range pricingMap {
		modelEnableGroups[p.ModelName] = p.EnableGroup
		modelQuotaTypeMap[p.ModelName] = p.QuotaType
	}
	modelEnableGroupsLock.Unlock()

	lastGetPricingTime = time.Now()
}

// GetSupportedEndpointMap 返回全局端点到路径的映射
func GetSupportedEndpointMap() map[string]common.EndpointInfo {
	return supportedEndpointMap
}
