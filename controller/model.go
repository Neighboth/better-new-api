package controller

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/ai360"
	"github.com/QuantumNous/new-api/relay/channel/lingyiwanwu"
	"github.com/QuantumNous/new-api/relay/channel/minimax"
	"github.com/QuantumNous/new-api/relay/channel/moonshot"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/byog"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

// https://platform.openai.com/docs/api-reference/models/list

var openAIModels []dto.OpenAIModels
var openAIModelsMap map[string]dto.OpenAIModels
var channelId2Models map[int][]string

func init() {
	// https://platform.openai.com/docs/models/model-endpoint-compatibility
	for i := 0; i < constant.APITypeDummy; i++ {
		if i == constant.APITypeAIProxyLibrary {
			continue
		}
		adaptor := relay.GetAdaptor(i)
		channelName := adaptor.GetChannelName()
		modelNames := adaptor.GetModelList()
		for _, modelName := range modelNames {
			openAIModels = append(openAIModels, dto.OpenAIModels{
				Id:      modelName,
				Object:  "model",
				Created: 1626777600,
				OwnedBy: channelName,
			})
		}
	}
	for _, modelName := range ai360.ModelList {
		openAIModels = append(openAIModels, dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: ai360.ChannelName,
		})
	}
	for _, modelName := range moonshot.ModelList {
		openAIModels = append(openAIModels, dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: moonshot.ChannelName,
		})
	}
	for _, modelName := range lingyiwanwu.ModelList {
		openAIModels = append(openAIModels, dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: lingyiwanwu.ChannelName,
		})
	}
	for _, modelName := range minimax.ModelList {
		openAIModels = append(openAIModels, dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: minimax.ChannelName,
		})
	}
	for modelName, _ := range constant.MidjourneyModel2Action {
		openAIModels = append(openAIModels, dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: "midjourney",
		})
	}
	openAIModelsMap = make(map[string]dto.OpenAIModels)
	for _, aiModel := range openAIModels {
		openAIModelsMap[aiModel.Id] = aiModel
	}
	channelId2Models = make(map[int][]string)
	for i := 1; i <= constant.ChannelTypeDummy; i++ {
		apiType, success := common.ChannelType2APIType(i)
		if !success || apiType == constant.APITypeAIProxyLibrary {
			continue
		}
		meta := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: i,
		}}
		adaptor := relay.GetAdaptor(apiType)
		adaptor.Init(meta)
		channelId2Models[i] = adaptor.GetModelList()
	}
	openAIModels = lo.UniqBy(openAIModels, func(m dto.OpenAIModels) string {
		return m.Id
	})
}

func channelOwnerName(channelType int) string {
	apiType, success := common.ChannelType2APIType(channelType)
	if !success {
		return strings.ToLower(constant.GetChannelTypeName(channelType))
	}
	adaptor := relay.GetAdaptor(apiType)
	if adaptor == nil {
		return strings.ToLower(constant.GetChannelTypeName(channelType))
	}
	adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{
		ChannelType: channelType,
	}})
	if name := strings.TrimSpace(adaptor.GetChannelName()); name != "" {
		return name
	}
	return strings.ToLower(constant.GetChannelTypeName(channelType))
}

func getPreferredModelOwners(modelNames []string, groups []string) map[string]string {
	channelTypes, err := model.GetPreferredModelOwnerChannelTypes(modelNames, groups)
	if err != nil {
		common.SysLog(fmt.Sprintf("GetPreferredModelOwnerChannelTypes error: %v", err))
		return map[string]string{}
	}

	ownerByChannelType := make(map[int]string)
	owners := make(map[string]string, len(channelTypes))
	for modelName, channelType := range channelTypes {
		owner, ok := ownerByChannelType[channelType]
		if !ok {
			owner = channelOwnerName(channelType)
			ownerByChannelType[channelType] = owner
		}
		if owner != "" {
			owners[modelName] = owner
		}
	}
	return owners
}

func buildOpenAIModel(modelName string, ownerByModel map[string]string) dto.OpenAIModels {
	var oaiModel dto.OpenAIModels
	if staticModel, ok := openAIModelsMap[modelName]; ok {
		oaiModel = staticModel
	} else {
		oaiModel = dto.OpenAIModels{
			Id:      modelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: "custom",
		}
	}
	if owner, ok := ownerByModel[modelName]; ok && owner != "" {
		oaiModel.OwnedBy = owner
	}
	oaiModel.SupportedEndpointTypes = model.GetModelSupportEndpointTypes(modelName)
	return oaiModel
}

type modelListGroups struct {
	userGroup   string
	tokenGroup  string
	ownerGroups []string
}

func getModelListGroups(c *gin.Context) (modelListGroups, error) {
	tokenGroup := common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	if userGroup == "" && (tokenGroup == "" || tokenGroup == "auto") {
		var err error
		if c.GetInt("id") > 0 {
			userGroup, err = model.GetUserGroup(c.GetInt("id"), false)
			if err != nil {
				return modelListGroups{}, err
			}
		} else {
			// Anonymous catalogue of the installation: the default group,
			// the same models an account of the default group would see.
			userGroup = "default"
		}
	}

	if tokenGroup == "auto" {
		return modelListGroups{
			userGroup:   userGroup,
			tokenGroup:  tokenGroup,
			ownerGroups: service.GetRequestAutoGroups(c, userGroup),
		}, nil
	}

	group := userGroup
	if tokenGroup != "" {
		group = tokenGroup
	}
	return modelListGroups{
		userGroup:   userGroup,
		tokenGroup:  tokenGroup,
		ownerGroups: []string{group},
	}, nil
}

func ListModels(c *gin.Context, modelType int) {
	acceptUnsetRatioModel := operation_setting.SelfUseModeEnabled
	if !acceptUnsetRatioModel {
		userId := c.GetInt("id")
		if userId > 0 {
			userSettings, _ := model.GetUserSetting(userId, false)
			if userSettings.AcceptUnsetRatioModel {
				acceptUnsetRatioModel = true
			}
		}
	}

	userModelNames := make([]string, 0)
	groups, err := getModelListGroups(c)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "get user group failed",
		})
		return
	}
	ownerGroups := groups.ownerGroups
	modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
	var tokenModelLimit map[string]bool
	if modelLimitEnable {
		s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
		if ok {
			tokenModelLimit, _ = s.(map[string]bool)
		}
		if tokenModelLimit == nil {
			tokenModelLimit = map[string]bool{}
		}
	}
	models := service.GetGroupsEnabledModels(ownerGroups)
	for _, modelName := range models {
		if modelLimitEnable {
			matchingName := ratio_setting.FormatMatchingModelName(modelName)
			if !tokenModelLimit[modelName] && !tokenModelLimit[matchingName] {
				continue
			}
		}
		billingModel := modelName
		if cfg, ok := model.GetPromptModelConfig(modelName); ok && strings.TrimSpace(cfg.SystemPrompt) != "" {
			billingModel = cfg.Backend
		}
		if !acceptUnsetRatioModel && !helper.HasModelBillingConfig(billingModel) {
			continue
		}
		userModelNames = append(userModelNames, modelName)
	}

	ownerByModel := map[string]string{}
	if len(ownerGroups) > 0 {
		ownerByModel = getPreferredModelOwners(userModelNames, ownerGroups)
	}
	userOpenAiModels := make([]dto.OpenAIModels, 0, len(userModelNames)+1)
	// The virtual model of the Auto Model feature is offered first: it is the
	// model a client that does not know the catalogue should ask for.
	if operation_setting.GetAutoModelSetting().Enabled {
		userOpenAiModels = append(userOpenAiModels, dto.OpenAIModels{
			Id:      operation_setting.AutoModelName,
			Object:  "model",
			Created: 1626777600,
			OwnedBy: "auto",
		})
	}
	for _, modelName := range userModelNames {
		userOpenAiModels = append(userOpenAiModels, buildOpenAIModel(modelName, ownerByModel))
	}

	// Inject BYOG Catalog models if enabled (Section 2.4)
	if model.IsByogGloballyEnabled() {
		existingIds := make(map[string]bool)
		for _, m := range userOpenAiModels {
			existingIds[m.Id] = true
		}
		onlineSessions := byog.GlobalHub.GetAllOnlineNodes()
		installedSet := make(map[string]bool)
		for _, sess := range onlineSessions {
			for m, has := range sess.InstalledModels {
				if has {
					if trimmed := strings.TrimSpace(m); trimmed != "" {
						installedSet[trimmed] = true
					}
				}
			}
			if n, nErr := model.GetByogNodeByNodeId(sess.NodeId); nErr == nil && n != nil && strings.TrimSpace(n.InstalledModels) != "" {
				var nodeInstalled []string
				if common.UnmarshalJsonStr(n.InstalledModels, &nodeInstalled) == nil {
					for _, m := range nodeInstalled {
						if trimmed := strings.TrimSpace(m); trimmed != "" {
							installedSet[trimmed] = true
						}
					}
				}
			}
		}
		if byogModels, err := model.GetAllByogModels(true); err == nil {
			for _, bm := range byogModels {
				if !installedSet[bm.ModelId] {
					continue
				}
				if !existingIds[bm.ModelId] {
					userOpenAiModels = append(userOpenAiModels, dto.OpenAIModels{
						Id:      bm.ModelId,
						Object:  "model",
						Created: int(bm.CreatedAt),
						OwnedBy: bm.Vendor,
					})
					existingIds[bm.ModelId] = true
				}
			}
		}
	}

	// Inject enabled & running Model Deployments
	if deployments, depErr := model.ListNotebookDeployments(""); depErr == nil && len(deployments) > 0 {
		existingDepIds := make(map[string]bool, len(userOpenAiModels))
		for _, m := range userOpenAiModels {
			existingDepIds[m.Id] = true
		}
		for _, dep := range deployments {
			if dep.Enabled == 2 || !strings.EqualFold(dep.Status, "running") || strings.TrimSpace(dep.EndpointURL) == "" {
				continue
			}
			modelID := dep.EffectiveModelID()
			if modelID == "" || existingDepIds[modelID] {
				continue
			}
			groupAllowed := len(ownerGroups) == 0
			depGroup := strings.TrimSpace(dep.Group)
			if depGroup == "" {
				depGroup = "default"
			}
			for _, g := range strings.Split(depGroup, ",") {
				g = strings.TrimSpace(g)
				if g == "all" {
					groupAllowed = true
					break
				}
				for _, og := range ownerGroups {
					if strings.EqualFold(g, og) || og == "auto" {
						groupAllowed = true
						break
					}
				}
				if groupAllowed {
					break
				}
			}
			if !groupAllowed {
				continue
			}
			userOpenAiModels = append(userOpenAiModels, dto.OpenAIModels{
				Id:      modelID,
				Object:  "model",
				Created: int(dep.CreatedTime),
				OwnedBy: dep.Provider,
			})
			existingDepIds[modelID] = true
		}
	}

	// Inject private per-user Auto Model aliases (visible ONLY to this user)
	if aliases, aErr := model.ListUserModelAliases(c.GetInt("id")); aErr == nil && len(aliases) > 0 {
		seenAlias := make(map[string]bool, len(userOpenAiModels))
		for _, m := range userOpenAiModels {
			seenAlias[m.Id] = true
		}
		for _, a := range aliases {
			if a.Alias != "" && !seenAlias[a.Alias] {
				userOpenAiModels = append(userOpenAiModels, dto.OpenAIModels{
					Id:      a.Alias,
					Object:  "model",
					Created: int(a.CreatedAt),
					OwnedBy: "custom-alias",
				})
				seenAlias[a.Alias] = true
			}
		}
	}

	// Inject private per-user actively hosted fine-tuned models (visible ONLY to owning user)
	if userId := c.GetInt("id"); userId > 0 && service.IsFineTuningServingEnabled() {
		if activeJobs, ftErr := model.ListUserActiveServingFineTuningJobs(userId); ftErr == nil && len(activeJobs) > 0 {
			seenFT := make(map[string]bool, len(userOpenAiModels))
			for _, m := range userOpenAiModels {
				seenFT[m.Id] = true
			}
			for _, job := range activeJobs {
				mID := strings.TrimSpace(job.FineTunedModel)
				if mID == "" || seenFT[mID] {
					continue
				}
				if modelLimitEnable && !tokenModelLimit[mID] {
					continue
				}
				userOpenAiModels = append(userOpenAiModels, dto.OpenAIModels{
					Id:      mID,
					Object:  "model",
					Created: int(job.CreatedAt),
					OwnedBy: "fine-tuned",
				})
				seenFT[mID] = true
			}
		}
	}

	switch modelType {
	case constant.ChannelTypeAnthropic:
		useranthropicModels := make([]dto.AnthropicModel, len(userOpenAiModels))
		for i, model := range userOpenAiModels {
			useranthropicModels[i] = dto.AnthropicModel{
				ID:          model.Id,
				CreatedAt:   time.Unix(int64(model.Created), 0).UTC().Format(time.RFC3339),
				DisplayName: model.Id,
				Type:        "model",
			}
		}
		firstID := ""
		lastID := ""
		if len(useranthropicModels) > 0 {
			firstID = useranthropicModels[0].ID
			lastID = useranthropicModels[len(useranthropicModels)-1].ID
		}
		c.JSON(200, gin.H{
			"data":     useranthropicModels,
			"first_id": firstID,
			"has_more": false,
			"last_id":  lastID,
		})
	case constant.ChannelTypeGemini:
		userGeminiModels := make([]dto.GeminiModel, len(userOpenAiModels))
		for i, model := range userOpenAiModels {
			userGeminiModels[i] = dto.GeminiModel{
				Name:        model.Id,
				DisplayName: model.Id,
			}
		}
		c.JSON(200, gin.H{
			"models":        userGeminiModels,
			"nextPageToken": nil,
		})
	default:
		c.JSON(200, gin.H{
			"success": true,
			"data":    userOpenAiModels,
			"object":  "list",
		})
	}
}

func ChannelListModels(c *gin.Context) {
	if c.Query("scope") == "site" {
		// Settings need the installation's catalogue, not the static list used
		// when adding channels. Pricing already resolves metadata name rules
		// and excludes disabled models, without limiting this list to one group.
		type siteModel struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		}
		pricing := model.GetPricing()
		models := make([]siteModel, 0, len(pricing))
		for _, item := range pricing {
			name := strings.TrimSpace(item.DisplayName)
			if name == "" {
				name = item.ModelName
			}
			models = append(models, siteModel{ID: item.ModelName, DisplayName: name})
		}
		sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
		common.ApiSuccess(c, models)
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"data":    openAIModels,
	})
}

func DashboardListModels(c *gin.Context) {
	c.JSON(200, gin.H{
		"success": true,
		"data":    channelId2Models,
	})
}

func EnabledListModels(c *gin.Context) {
	c.JSON(200, gin.H{
		"success": true,
		"data":    model.GetEnabledModels(),
	})
}

func RetrieveModel(c *gin.Context, modelType int) {
	modelId := c.Param("model")
	if aiModel, ok := openAIModelsMap[modelId]; ok {
		switch modelType {
		case constant.ChannelTypeAnthropic:
			c.JSON(200, dto.AnthropicModel{
				ID:          aiModel.Id,
				CreatedAt:   time.Unix(int64(aiModel.Created), 0).UTC().Format(time.RFC3339),
				DisplayName: aiModel.Id,
				Type:        "model",
			})
		default:
			c.JSON(200, aiModel)
		}
		return
	}

	if model.IsByogGloballyEnabled() {
		if bm, err := model.GetByogModelByModelId(modelId); err == nil && bm != nil && bm.IsEnabled {
			switch modelType {
			case constant.ChannelTypeAnthropic:
				c.JSON(200, dto.AnthropicModel{
					ID:          bm.ModelId,
					CreatedAt:   time.Unix(bm.CreatedAt, 0).UTC().Format(time.RFC3339),
					DisplayName: bm.ModelId,
					Type:        "model",
				})
			default:
				c.JSON(200, dto.OpenAIModels{
					Id:      bm.ModelId,
					Object:  "model",
					Created: int(bm.CreatedAt),
					OwnedBy: bm.Vendor,
				})
			}
			return
		}
	}

	openAIError := types.OpenAIError{
		Message: fmt.Sprintf("The model '%s' does not exist", modelId),
		Type:    "invalid_request_error",
		Param:   "model",
		Code:    "model_not_found",
	}
	c.JSON(200, gin.H{
		"error": openAIError,
	})
}
