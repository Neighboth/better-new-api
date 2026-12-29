package common

import "github.com/QuantumNous/new-api/constant"

func ChannelType2APIType(channelType int) (int, bool) {
	apiType := -1
	switch channelType {
	case constant.ChannelTypeOpenAI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeAnthropic:
		apiType = constant.APITypeAnthropic
	case constant.ChannelTypeBaidu:
		apiType = constant.APITypeBaidu
	case constant.ChannelTypePaLM:
		apiType = constant.APITypePaLM
	case constant.ChannelTypeZhipu:
		apiType = constant.APITypeZhipu
	case constant.ChannelTypeAli:
		apiType = constant.APITypeAli
	case constant.ChannelTypeXunfei:
		apiType = constant.APITypeXunfei
	case constant.ChannelTypeAIProxyLibrary:
		apiType = constant.APITypeAIProxyLibrary
	case constant.ChannelTypeTencent:
		apiType = constant.APITypeTencent
	case constant.ChannelTypeGemini:
		apiType = constant.APITypeGemini
	case constant.ChannelTypeZhipu_v4:
		apiType = constant.APITypeZhipuV4
	case constant.ChannelTypeOllama:
		apiType = constant.APITypeOllama
	case constant.ChannelTypePerplexity:
		apiType = constant.APITypePerplexity
	case constant.ChannelTypeAws:
		apiType = constant.APITypeAws
	case constant.ChannelTypeCohere:
		apiType = constant.APITypeCohere
	case constant.ChannelTypeDify:
		apiType = constant.APITypeDify
	case constant.ChannelTypeJina:
		apiType = constant.APITypeJina
	case constant.ChannelCloudflare:
		apiType = constant.APITypeCloudflare
	case constant.ChannelTypeSiliconFlow:
		apiType = constant.APITypeSiliconFlow
	case constant.ChannelTypeVertexAi:
		apiType = constant.APITypeVertexAi
	case constant.ChannelTypeMistral:
		apiType = constant.APITypeMistral
	case constant.ChannelTypeDeepSeek:
		apiType = constant.APITypeDeepSeek
	case constant.ChannelTypeMokaAI:
		apiType = constant.APITypeMokaAI
	case constant.ChannelTypeVolcEngine:
		apiType = constant.APITypeVolcEngine
	case constant.ChannelTypeBaiduV2:
		apiType = constant.APITypeBaiduV2
	case constant.ChannelTypeOpenRouter:
		apiType = constant.APITypeOpenRouter
	case constant.ChannelTypeXinference:
		apiType = constant.APITypeXinference
	case constant.ChannelTypeXai:
		apiType = constant.APITypeXai
	case constant.ChannelTypeCoze:
		apiType = constant.APITypeCoze
	case constant.ChannelTypeJimeng:
		apiType = constant.APITypeJimeng
	case constant.ChannelTypeMoonshot:
		apiType = constant.APITypeMoonshot
	case constant.ChannelTypeSubmodel:
		apiType = constant.APITypeSubmodel
	case constant.ChannelTypeMiniMax:
		apiType = constant.APITypeMiniMax
	case constant.ChannelTypeReplicate:
		apiType = constant.APITypeReplicate
	case constant.ChannelTypeCodex:
		apiType = constant.APITypeCodex
	case constant.ChannelTypeAdvancedCustom:
		apiType = constant.APITypeAdvancedCustom
	case constant.ChannelTypeSub2API:
		apiType = constant.APITypeSub2API
	case constant.ChannelTypeNewAPI:
		apiType = constant.APITypeNewAPI
	case constant.ChannelTypeAntigravity:
		apiType = constant.APITypeAntigravity
	case constant.ChannelTypeAgnes:
		apiType = constant.APITypeAgnes
	case constant.ChannelTypeDeepSeekWeb:
		apiType = constant.APITypeDeepSeekWeb
	case constant.ChannelTypeAepi:
		apiType = constant.APITypeAepi
	case constant.ChannelTypeOpenCode:
		apiType = constant.APITypeOpenCode
	case constant.ChannelTypeGroq:
		apiType = constant.APITypeGroq
	case constant.ChannelTypeClaudeSub:
		apiType = constant.APITypeClaudeSub
	case constant.ChannelTypeKiloCodeAnon:
		apiType = constant.APITypeKiloCodeAnon
	case constant.ChannelTypeOHVCloudAnon:
		apiType = constant.APITypeOHVCloudAnon
	case constant.ChannelTypeOrcaRouter:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeNumes:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeSalgRouter:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeFreepi:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeSandBase:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeWowRouter:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeTokenRouter:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeRequesty:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeNvidiaNIM:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeRouteway:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypePlugsky:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeMeganova:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypePawanKrd:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeRoutMy:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeExosAI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeLLMAPI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeTrustedRouter:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeNanoGPT:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeTogetherAI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeFireworksAI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeCerebras:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeSambaNova:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeHyperbolic:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeNebius:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeChutes:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeVeniceAI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeFeatherless:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeAIMLAPI:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypePortkey:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeHeliconeGateway:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeVercelAIGateway:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeOpper:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeLLM7:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeGLHF:
		apiType = constant.APITypeOpenAI
	case constant.ChannelTypeDeepGram:
		apiType = constant.APITypeDeepGram
	}
	if apiType == -1 {
		return constant.APITypeOpenAI, false
	}
	return apiType, true
}

func SupportsResponsesCompact(channelType, apiType int) bool {
	switch apiType {
	case constant.APITypeOpenAI,
		constant.APITypeCodex,
		constant.APITypeAdvancedCustom,
		constant.APITypeSub2API,
		constant.APITypeNewAPI:
		return true
	default:
		return false
	}
}
