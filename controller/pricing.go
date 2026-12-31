package controller

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/byog"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func filterPricingByUsableGroups(pricing []model.Pricing, usableGroup map[string]string) []model.Pricing {
	if len(pricing) == 0 {
		return pricing
	}
	if len(usableGroup) == 0 {
		return []model.Pricing{}
	}

	filtered := make([]model.Pricing, 0, len(pricing))
	for _, item := range pricing {
		if common.StringsContains(item.EnableGroup, "all") {
			filtered = append(filtered, item)
			continue
		}
		for _, group := range item.EnableGroup {
			if _, ok := usableGroup[group]; ok {
				filtered = append(filtered, item)
				break
			}
		}
	}
	return filtered
}

// pricingUptime is the measured uptime of every model of the square.
//
// The uptime of a card is the uptime of the requests that the gateway served,
// it is not the uptime of a channel probe and it is never a value of the
// panel: a model that served no request in the window carries no entry and the
// card shows a dash. The answer is cached for the length of the pricing cache,
// the square asks for it on every page load.
type pricingUptimeEntry struct {
	Rate    float64
	History []*float64
	AvgTps  float64
}

var pricingUptimeCache = struct {
	sync.Mutex
	fetchedAt time.Time
	models    map[string]pricingUptimeEntry
	channels  map[int]pricingUptimeEntry
}{}

const pricingUptimeTTL = 30 * time.Second

// loadPricingUptime returns the measured performance of every model and every
// channel (provider). The uptime of a provider row is the rate of the requests
// that this provider actually served, not a copy of the model-level rate: a
// provider without a measurement stays absent and its row shows a dash.
func loadPricingUptime() (map[string]pricingUptimeEntry, map[int]pricingUptimeEntry) {
	pricingUptimeCache.Lock()
	defer pricingUptimeCache.Unlock()
	if len(pricingUptimeCache.models) > 0 && time.Since(pricingUptimeCache.fetchedAt) < pricingUptimeTTL {
		return pricingUptimeCache.models, pricingUptimeCache.channels
	}

	models := map[string]pricingUptimeEntry{}
	channels := map[int]pricingUptimeEntry{}
	// The window of the card is the last day, the same window the card draws.
	summary, err := perfmetrics.QuerySummaryAll(24, nil)
	if err == nil {
		for _, item := range summary.Models {
			// One entry per hour of the window: the slot of an hour without
			// requests stays in the list as a nil so that every entry keeps
			// the hour the backend measured it on. Dropping those hours would
			// slide the traffic of the day to the newest slots of the strip
			// and report an incident of the morning as an incident of now.
			history := make([]*float64, len(item.UptimeBuckets))
			for index, bucket := range item.UptimeBuckets {
				if bucket.RequestCount == 0 {
					continue
				}
				rate := bucket.SuccessRate
				history[index] = &rate
			}
			models[item.ModelName] = pricingUptimeEntry{Rate: item.SuccessRate, History: history, AvgTps: item.AvgTps}
		}
	}
	if channelSummary, channelErr := perfmetrics.QueryChannelSummaryAll(24); channelErr == nil {
		for channelId, item := range channelSummary {
			history := make([]*float64, len(item.UptimeBuckets))
			for index, bucket := range item.UptimeBuckets {
				if bucket.RequestCount == 0 {
					continue
				}
				rate := bucket.SuccessRate
				history[index] = &rate
			}
			channels[channelId] = pricingUptimeEntry{Rate: item.SuccessRate, History: history, AvgTps: item.AvgTps}
		}
	}

	pricingUptimeCache.models = models
	pricingUptimeCache.channels = channels
	pricingUptimeCache.fetchedAt = time.Now()
	return models, channels
}

// applyPricingUptime writes the measured uptime into the pricing payload.
//
// Every provider row carries the measurement of its own channel; a channel
// that served no measured request keeps Uptime nil instead of borrowing the
// model-level rate, so the provider table never shows the same number for
// every provider.
func applyPricingUptime(pricing []model.Pricing) []model.Pricing {
	_, channelUptimes := loadPricingUptime()
	if len(channelUptimes) == 0 {
		return pricing
	}
	// The channels of the cached pricing are shared by every request of the
	// square: the payload of a request is written on a copy of them.
	enriched := make([]model.Pricing, len(pricing))
	for index, item := range pricing {
		if len(item.Channels) > 0 {
			channels := make([]model.PricingChannel, len(item.Channels))
			copy(channels, item.Channels)
			item.Channels = channels
			for channelIndex := range channels {
				entry, ok := channelUptimes[channels[channelIndex].Id]
				if !ok {
					continue
				}
				rate := entry.Rate
				channels[channelIndex].Uptime = &rate
				channels[channelIndex].UptimeHistory = entry.History
				if entry.AvgTps > 0 {
					channels[channelIndex].TPS = entry.AvgTps
				}
			}
		}
		enriched[index] = item
	}
	return enriched
}

// Studio membership comes from runtime settings, including legacy single-model
// entries. Keep disabled entries in the map so they never fall through to chat.
func applyPricingNavigation(pricing []model.Pricing, settings *operation_setting.PlaygroundSetting) []model.Pricing {
	media := make(map[string]bool)
	for _, option := range settings.ImageModelOptions() {
		media[option.Model] = settings.ImageEnabled
	}
	for _, option := range settings.VideoModelOptions() {
		media[option.Model] = media[option.Model] || settings.VideoEnabled
	}
	hidden := make(map[string]bool, len(settings.PlaygroundHiddenModels))
	for _, name := range settings.PlaygroundHiddenModels {
		hidden[strings.TrimSpace(name)] = true
	}
	result := slices.Clone(pricing)
	for i := range result {
		item := &result[i]
		item.TryTarget = ""
		if item.AgentOnly || item.ModelName == "" {
			continue
		}
		if enabled, registered := media[item.ModelName]; registered {
			if enabled && settings.StudioEnabled {
				item.TryTarget = "studio"
			}
			continue
		}
		if hidden[item.ModelName] || (len(item.OutputModalities) > 0 && !slices.Contains(item.OutputModalities, "text")) {
			continue
		}
		if len(item.SupportedEndpointTypes) == 0 || slices.ContainsFunc(item.SupportedEndpointTypes, func(endpoint constant.EndpointType) bool {
			switch endpoint {
			case constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeAnthropic, constant.EndpointTypeGemini:
				return true
			}
			return false
		}) {
			item.TryTarget = "playground"
		}
	}
	return result
}

func GetPricing(c *gin.Context) {
	pricing := model.GetPricing()
	userId, exists := c.Get("id")
	usableGroup := map[string]string{}
	groupRatio := map[string]float64{}
	for s, f := range ratio_setting.GetGroupRatioCopy() {
		groupRatio[s] = f
	}
	var group string
	if exists {
		user, err := model.GetUserCache(userId.(int))
		if err == nil {
			group = user.Group
			for g := range groupRatio {
				ratio, ok := ratio_setting.GetGroupGroupRatio(group, g)
				if ok {
					groupRatio[g] = ratio
				}
			}
		}
	}

	usableGroup = service.GetUserUsableGroups(group)
	pricing = filterPricingByUsableGroups(pricing, usableGroup)
	// Append enabled BYOG Community Edge Compute models so they are visible on Model Square
	byogModels, err := model.GetAllByogModels(true)
	if err == nil && len(byogModels) > 0 {
		byogSetting, _ := model.GetByogSetting()
		onlineSessions := byog.GlobalHub.GetAllOnlineNodes()
		runnableModelSet := make(map[string]bool)
		for _, s := range onlineSessions {
			n, err := model.GetByogNodeByNodeId(s.NodeId)
			if err != nil || n == nil {
				continue
			}
			if n.Status == "banned" || n.OperatingMode == "mode_a" {
				continue
			}
			var installed []string
			if strings.TrimSpace(n.InstalledModels) != "" {
				_ = common.UnmarshalJsonStr(n.InstalledModels, &installed)
			}
			if sess, ok := byog.GlobalHub.GetSession(n.NodeId); ok && sess != nil && len(sess.InstalledModels) > 0 {
				for m, has := range sess.InstalledModels {
					if has && strings.TrimSpace(m) != "" {
						installed = append(installed, m)
					}
				}
			}
			for _, m := range installed {
				if trimmed := strings.TrimSpace(m); trimmed != "" {
					runnableModelSet[trimmed] = true
				}
			}
		}

		for _, bm := range byogModels {
			// Item 8: Only show models that connected online community nodes can actually run
			if len(onlineSessions) == 0 || !runnableModelSet[bm.ModelId] {
				continue
			}

			var pricePerMillion float64 = 0.40
			if byogSetting != nil {
				switch bm.PricingTier {
				case 1:
					pricePerMillion = byogSetting.Tier1CustomerPrice
				case 2:
					pricePerMillion = byogSetting.Tier2CustomerPrice
				case 3:
					pricePerMillion = byogSetting.Tier3CustomerPrice
				default:
					pricePerMillion = 0.20
				}
			}
			ratio := pricePerMillion / 2.0
			if ratio <= 0 {
				ratio = 0.1
			}

			epTypes := []constant.EndpointType{constant.EndpointTypeOpenAI}
			if bm.ModelType == "embedding" {
				epTypes = []constant.EndpointType{constant.EndpointTypeEmbeddings}
			}

			modelTags := bm.Tags
			if strings.TrimSpace(modelTags) == "" {
				modelTags = "byog"
			}

			pricing = append(pricing, model.Pricing{
				ModelName:              bm.ModelId,
				Description:            fmt.Sprintf("%s (%s BYOG Edge Compute)", bm.ModelId, bm.ParamSize),
				Icon:                   "byog",
				Tags:                   modelTags,
				QuotaType:              0,
				ModelRatio:             ratio,
				ModelPrice:             pricePerMillion,
				OwnerBy:                "BYOG Network",
				CompletionRatio:        1.0,
				EnableGroup:            []string{"default", "user"},
				SupportedEndpointTypes: epTypes,
			})
		}
	}

	// Append enabled & running Model Deployments so they appear on Model Square
	if deployments, depErr := model.ListNotebookDeployments(""); depErr == nil && len(deployments) > 0 {
		seenDepModels := make(map[string]bool)
		for _, item := range pricing {
			seenDepModels[item.ModelName] = true
		}
		for _, dep := range deployments {
			if dep.Enabled == 2 || !strings.EqualFold(dep.Status, "running") || strings.TrimSpace(dep.EndpointURL) == "" {
				continue
			}
			modelID := dep.EffectiveModelID()
			if modelID == "" {
				continue
			}
			var depGroups []string
			groupAllowed := len(usableGroup) == 0
			rawGroup := strings.TrimSpace(dep.Group)
			if rawGroup == "" {
				rawGroup = "default"
			}
			for _, g := range strings.Split(rawGroup, ",") {
				g = strings.TrimSpace(g)
				if g == "" {
					continue
				}
				depGroups = append(depGroups, g)
				if g == "all" {
					groupAllowed = true
				} else if _, ok := usableGroup[g]; ok {
					groupAllowed = true
				}
			}
			if !groupAllowed {
				continue
			}
			if seenDepModels[modelID] {
				continue
			}
			seenDepModels[modelID] = true

			epTypes := []constant.EndpointType{constant.EndpointTypeOpenAI}
			switch strings.ToLower(strings.TrimSpace(dep.TaskType)) {
			case "image":
				epTypes = []constant.EndpointType{constant.EndpointTypeImageGeneration}
			case "video":
				epTypes = []constant.EndpointType{constant.EndpointTypeOpenAIVideo}
			case "audio":
				epTypes = []constant.EndpointType{constant.EndpointTypeAudioSpeech}
			case "embeddings":
				epTypes = []constant.EndpointType{constant.EndpointTypeEmbeddings}
			}

			pricing = append(pricing, model.Pricing{
				ModelName:              modelID,
				Description:            fmt.Sprintf("%s (%s - %s)", modelID, dep.Provider, dep.Accelerator),
				Icon:                   dep.Provider,
				Tags:                   dep.Provider,
				QuotaType:              0,
				ModelRatio:             1.0,
				OwnerBy:                dep.Provider,
				CompletionRatio:        1.0,
				EnableGroup:            depGroups,
				SupportedEndpointTypes: epTypes,
			})
		}
	}

	// The virtual model of the Auto Model feature. It is appended after the
	// filter of the groups on purpose: it belongs to every group, it carries no
	// price and the request is billed as the model the router chose.
	if operation_setting.GetAutoModelSetting().Enabled {
		// The auto model carries no description of its own: like every other
		// model of the catalogue it gets its description and its look from the
		// model settings of the administrator (an entry of the models panel
		// named "auto"), never from the server. Only what the administrator
		// wrote applies; the rest keeps the server defaults.
		autoPricing := model.Pricing{
			ModelName:              operation_setting.AutoModelName,
			Icon:                   "auto",
			Tags:                   "auto",
			QuotaType:              0,
			OwnerBy:                "auto",
			EnableGroup:            []string{"all"},
			SupportedEndpointTypes: []constant.EndpointType{constant.EndpointTypeOpenAI},
			AutoModel:              true,
		}
		if meta, err := model.GetModelMetaExact(operation_setting.AutoModelName); err == nil {
			autoPricing.ID = meta.Id
			autoPricing.ArtificialAnalysisDisabled = meta.ArtificialAnalysisDisabled
			autoPricing.InputModalities = meta.InputModalities
			autoPricing.OutputModalities = meta.OutputModalities
			autoPricing.OfficialStatusProvider = meta.OfficialStatusProvider
			autoPricing.OfficialStatusComponent = meta.OfficialStatusComponent
			autoPricing.DisplayName = meta.DisplayName
			autoPricing.Tagline = meta.Tagline
			autoPricing.PropertyBoxes = meta.PropertyBoxes
			autoPricing.Localizations = meta.Localizations
			autoPricing.Description = meta.Description
			autoPricing.ArtificialAnalysisID = meta.ArtificialAnalysisID
			if meta.Icon != "" {
				autoPricing.Icon = meta.Icon
			}
			if meta.Tags != "" {
				autoPricing.Tags = meta.Tags
			}
			autoPricing.VendorID = meta.VendorID
			autoPricing.IsPinned = meta.IsPinned
			autoPricing.PinOrder = meta.PinOrder
			autoPricing.PinColor = meta.PinColor
			autoPricing.AnnouncementBar = meta.AnnouncementBar
		}
		pricing = append(pricing, autoPricing)
	}

	// Append the logged-in user's own active (or auto-wake sleeping) private fine-tuned
	// models and personal Auto Models to Model Plaza ONLY when logged in as that owning user.
	if exists {
		if uid, ok := userId.(int); ok && uid > 0 {
			seenPrivate := make(map[string]bool, len(pricing))
			byName := make(map[string]model.Pricing, len(pricing))
			for _, item := range pricing {
				key := strings.ToLower(strings.TrimSpace(item.ModelName))
				seenPrivate[key] = true
				byName[key] = item
			}
			if service.IsFineTuningServingEnabled() {
				if ftJobs, ftErr := model.ListUserActiveServingFineTuningJobs(uid); ftErr == nil && len(ftJobs) > 0 {
					for _, job := range ftJobs {
						mID := strings.TrimSpace(job.FineTunedModel)
						if mID == "" || seenPrivate[strings.ToLower(mID)] {
							continue
						}
						seenPrivate[strings.ToLower(mID)] = true
						epTypes := []constant.EndpointType{constant.EndpointTypeOpenAI}
						switch strings.ToLower(strings.TrimSpace(job.TaskType)) {
						case "image":
							epTypes = []constant.EndpointType{constant.EndpointTypeImageGeneration}
						case "audio":
							epTypes = []constant.EndpointType{constant.EndpointTypeAudioSpeech, constant.EndpointTypeAudioTranscription}
						}
						desc := fmt.Sprintf("Private fine-tuned model (base: %s)", job.Model)
						if job.ServingStatus == "sleeping" {
							desc = fmt.Sprintf("Private fine-tuned model (sleeping, auto-wakes on request; base: %s)", job.Model)
						}
						pricing = append(pricing, model.Pricing{
							ModelName:              mID,
							DisplayName:            mID,
							Description:            desc,
							Icon:                   "sparkles",
							Tags:                   "fine-tuned,private",
							QuotaType:              0,
							ModelRatio:             0,
							ModelPrice:             0,
							OwnerBy:                "Fine-Tuned",
							CompletionRatio:        1.0,
							EnableGroup:            []string{"all"},
							SupportedEndpointTypes: epTypes,
						})
					}
				}
			}
			if aliases, aliasErr := model.ListUserModelAliases(uid); aliasErr == nil && len(aliases) > 0 {
				for _, a := range aliases {
					aliasID := strings.TrimSpace(a.Alias)
					if aliasID == "" || seenPrivate[strings.ToLower(aliasID)] {
						continue
					}
					seenPrivate[strings.ToLower(aliasID)] = true
					desc := strings.TrimSpace(a.Description)
					if desc == "" {
						desc = fmt.Sprintf("Personal Auto Model routing to %s", a.TargetModel)
					}
					entry := model.Pricing{
						ModelName:              aliasID,
						DisplayName:            aliasID,
						Description:            desc,
						Icon:                   "sparkles",
						Tags:                   "auto-model,private",
						QuotaType:              0,
						ModelRatio:             0,
						ModelPrice:             0,
						OwnerBy:                "Auto Model",
						CompletionRatio:        1.0,
						EnableGroup:            []string{"all"},
						SupportedEndpointTypes: []constant.EndpointType{constant.EndpointTypeOpenAI},
						AutoModel:              true,
					}
					if target, found := byName[strings.ToLower(strings.TrimSpace(a.TargetModel))]; found {
						entry.QuotaType = target.QuotaType
						entry.ModelRatio = target.ModelRatio
						entry.ModelPrice = target.ModelPrice
						entry.CompletionRatio = target.CompletionRatio
						if len(target.SupportedEndpointTypes) > 0 {
							entry.SupportedEndpointTypes = target.SupportedEndpointTypes
						}
					}
					pricing = append(pricing, entry)
				}
			}
		}
	}

	pricing = applyPricingUptime(pricing)
	pricing = applyPricingNavigation(pricing, operation_setting.GetPlaygroundSetting())

	c.JSON(200, gin.H{
		"success":            true,
		"data":               pricing,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        service.GetUserAutoGroup(group),
		"always_cache_hit":   operation_setting.GetQuotaSetting().AlwaysCacheHit,
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "重置模型倍率成功",
	})
}
