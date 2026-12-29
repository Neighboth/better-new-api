package constant

const (
	ChannelTypeUnknown        = 0
	ChannelTypeOpenAI         = 1
	ChannelTypeMidjourney     = 2
	ChannelTypeAzure          = 3
	ChannelTypeOllama         = 4
	ChannelTypeMidjourneyPlus = 5
	ChannelTypeOpenAIMax      = 6
	ChannelTypeOhMyGPT        = 7
	ChannelTypeCustom         = 8
	ChannelTypeAILS           = 9
	ChannelTypeAIProxy        = 10
	ChannelTypePaLM           = 11
	ChannelTypeAPI2GPT        = 12
	ChannelTypeAIGC2D         = 13
	ChannelTypeAnthropic      = 14
	ChannelTypeBaidu          = 15
	ChannelTypeZhipu          = 16
	ChannelTypeAli            = 17
	ChannelTypeXunfei         = 18
	ChannelType360            = 19
	ChannelTypeOpenRouter     = 20
	ChannelTypeAIProxyLibrary = 21
	ChannelTypeFastGPT        = 22
	ChannelTypeTencent        = 23
	ChannelTypeGemini         = 24
	ChannelTypeMoonshot       = 25
	ChannelTypeZhipu_v4       = 26
	ChannelTypePerplexity     = 27
	ChannelTypeLingYiWanWu    = 31
	ChannelTypeAws            = 33
	ChannelTypeCohere         = 34
	ChannelTypeMiniMax        = 35
	ChannelTypeSunoAPI        = 36
	ChannelTypeDify           = 37
	ChannelTypeJina           = 38
	ChannelCloudflare         = 39
	ChannelTypeSiliconFlow    = 40
	ChannelTypeVertexAi       = 41
	ChannelTypeMistral        = 42
	ChannelTypeDeepSeek       = 43
	ChannelTypeMokaAI         = 44
	ChannelTypeVolcEngine     = 45
	ChannelTypeBaiduV2        = 46
	ChannelTypeXinference     = 47
	ChannelTypeXai            = 48
	ChannelTypeCoze           = 49
	ChannelTypeKling          = 50
	ChannelTypeJimeng         = 51
	ChannelTypeVidu           = 52
	ChannelTypeSubmodel       = 53
	ChannelTypeDoubaoVideo    = 54
	ChannelTypeSora           = 55
	ChannelTypeReplicate      = 56
	ChannelTypeCodex          = 57
	ChannelTypeAdvancedCustom = 58
	ChannelTypeSub2API        = 59
	ChannelTypeNewAPI         = 60
	ChannelTypeAntigravity    = 61
	ChannelTypeAgnes          = 62
	ChannelTypeDeepSeekWeb    = 63
	ChannelTypeAepi           = 64
	ChannelTypeOpenCode       = 65
	ChannelTypeGroq           = 66
	ChannelTypeClaudeSub      = 67
	ChannelTypeKiloCodeAnon   = 68
	ChannelTypeOHVCloudAnon   = 69
	ChannelTypeOrcaRouter         = 70
	ChannelTypeNumes              = 71
	ChannelTypeSalgRouter         = 72
	ChannelTypeFreepi             = 73
	ChannelTypeSandBase           = 74
	ChannelTypeWowRouter          = 75
	ChannelTypeTokenRouter        = 76
	ChannelTypeRequesty           = 77
	ChannelTypeNvidiaNIM          = 78
	ChannelTypeRouteway           = 79
	ChannelTypePlugsky            = 80
	ChannelTypeMeganova           = 81
	ChannelTypePawanKrd           = 82
	ChannelTypeRoutMy             = 83
	ChannelTypeExosAI             = 84
	ChannelTypeLLMAPI             = 85
	ChannelTypeTrustedRouter      = 86
	ChannelTypeNanoGPT            = 87
	ChannelTypeTogetherAI         = 88
	ChannelTypeFireworksAI        = 89
	ChannelTypeCerebras           = 90
	ChannelTypeSambaNova          = 91
	ChannelTypeHyperbolic         = 92
	ChannelTypeNebius             = 93
	ChannelTypeChutes             = 94
	ChannelTypeVeniceAI           = 95
	ChannelTypeFeatherless        = 96
	ChannelTypeAIMLAPI            = 97
	ChannelTypePortkey            = 98
	ChannelTypeHeliconeGateway    = 99
	ChannelTypeVercelAIGateway    = 100
	ChannelTypeOpper              = 101
	ChannelTypeLLM7               = 102
	ChannelTypeGLHF               = 103
	ChannelTypeDeepGram           = 104
	ChannelTypeDummy          // this one is only for count, do not add any channel after this
)

var ChannelBaseURLs = []string{
	"",                                    // 0
	"https://api.openai.com",              // 1
	"https://oa.api2d.net",                // 2
	"",                                    // 3
	"http://localhost:11434",              // 4
	"https://api.openai-sb.com",           // 5
	"https://api.openaimax.com",           // 6
	"https://api.ohmygpt.com",             // 7
	"",                                    // 8
	"https://api.caipacity.com",           // 9
	"https://api.aiproxy.io",              // 10
	"",                                    // 11
	"https://api.api2gpt.com",             // 12
	"https://api.aigc2d.com",              // 13
	"https://api.anthropic.com",           // 14
	"https://aip.baidubce.com",            // 15
	"https://open.bigmodel.cn",            // 16
	"https://dashscope.aliyuncs.com",      // 17
	"",                                    // 18
	"https://api.360.cn",                  // 19
	"https://openrouter.ai/api",           // 20
	"https://api.aiproxy.io",              // 21
	"https://fastgpt.run/api/openapi",     // 22
	"https://hunyuan.tencentcloudapi.com", //23
	"https://generativelanguage.googleapis.com", //24
	"https://api.moonshot.cn",                   //25
	"https://open.bigmodel.cn",                  //26
	"https://api.perplexity.ai",                 //27
	"",                                          //28
	"",                                          //29
	"",                                          //30
	"https://api.lingyiwanwu.com",               //31
	"",                                          //32
	"",                                          //33
	"https://api.cohere.ai",                     //34
	"https://api.minimax.chat",                  //35
	"",                                          //36
	"https://api.dify.ai",                       //37
	"https://api.jina.ai",                       //38
	"https://api.cloudflare.com",                //39
	"https://api.siliconflow.cn",                //40
	"",                                          //41
	"https://api.mistral.ai",                    //42
	"https://api.deepseek.com",                  //43
	"https://api.moka.ai",                       //44
	"https://ark.cn-beijing.volces.com",         //45
	"https://qianfan.baidubce.com",              //46
	"",                                          //47
	"https://api.x.ai",                          //48
	"https://api.coze.cn",                       //49
	"https://api.klingai.com",                   //50
	"https://visual.volcengineapi.com",          //51
	"https://api.vidu.cn",                       //52
	"https://llm.submodel.ai",                   //53
	"https://ark.cn-beijing.volces.com",         //54
	"https://api.openai.com",                    //55
	"https://api.replicate.com",                 //56
	"https://chatgpt.com",                       //57
	"",                                          //58
	"",                                          //59
	"",                                          //60
	"https://cloudcode-pa.googleapis.com",       //61
	"https://api.agnes-ai.com",                  //62
	"https://chat.deepseek.com",                 //63
	"https://videoapi.aerobox.eu.cc",            //64
	"https://opencode.ai/inference/openai/v1",   //65
	"https://api.groq.com/openai",               //66
	"https://api.anthropic.com",                 //67 Claude subscription
	"https://ai-gateway.kilo.ai/api",            //68 Kilo Code Anon
	"https://oai.endpoints.kepler.ai.cloud.ovh.net", //69 OHVCloud Anon — no /v1 suffix; adaptors append it
	"https://api.orcarouter.ai/v1", // 70 OrcaRouter
	"https://api.numes.ai/api/v1", // 71 Numes
	"https://api.ai.salgr.top/v1", // 72 SalgRouter
	"https://inference.freepi.ai/v1", // 73 Freepi
	"https://api.sandbase.ai/v1", // 74 SandBase
	"https://api.wowrouter.org/v1", // 75 WowRouter
	"https://api.tokenrouter.io/v1", // 76 TokenRouter
	"https://router.requesty.ai/v1", // 77 Requesty AI
	"https://integrate.api.nvidia.com/v1", // 78 NVIDIA NIM
	"https://api.routeway.ai/v1", // 79 Routeway
	"https://api.plugsky.com/v1", // 80 Plugsky
	"https://api.meganova.ai/v1", // 81 Meganova.ai
	"https://api.pawan.krd/v1", // 82 Pawan.Krd
	"https://api.rout.my/v1", // 83 Rout.my
	"https://api.exosai.tech/v1", // 84 ExosAI
	"https://api.llmapi.ai/v1", // 85 LLM API
	"https://api.trustedrouter.com/v1", // 86 TrustedRouter
	"https://nano-gpt.com/api/v1", // 87 NanoGPT
	"https://api.together.xyz/v1", // 88 Together AI
	"https://api.fireworks.ai/inference/v1", // 89 Fireworks AI
	"https://api.cerebras.ai/v1", // 90 Cerebras
	"https://api.sambanova.ai/v1", // 91 SambaNova
	"https://api.hyperbolic.xyz/v1", // 92 Hyperbolic
	"https://api.studio.nebius.ai/v1", // 93 Nebius
	"https://llm.chutes.ai/v1", // 94 Chutes
	"https://api.venice.ai/api/v1", // 95 Venice AI
	"https://api.featherless.ai/v1", // 96 Featherless
	"https://api.aimlapi.com/v1", // 97 AIML API
	"https://api.portkey.ai/v1", // 98 Portkey
	"https://ai-gateway.helicone.ai/v1", // 99 Helicone AI Gateway
	"https://ai-gateway.vercel.sh/v1", // 100 Vercel AI Gateway
	"https://api.opper.ai/v1", // 101 Opper
	"https://api.llm7.io/v1", // 102 LLM7.io
	"https://glhf.chat/api/openai/v1", // 103 GLHF.chat
	"https://api.deepgram.com/v1", // 104 DeepGram
}

var ChannelTypeNames = map[int]string{
	ChannelTypeUnknown:        "Unknown",
	ChannelTypeOpenAI:         "OpenAI",
	ChannelTypeMidjourney:     "Midjourney",
	ChannelTypeAzure:          "Azure",
	ChannelTypeOllama:         "Ollama",
	ChannelTypeMidjourneyPlus: "MidjourneyPlus",
	ChannelTypeOpenAIMax:      "OpenAIMax",
	ChannelTypeOhMyGPT:        "OhMyGPT",
	ChannelTypeCustom:         "Custom",
	ChannelTypeAILS:           "AILS",
	ChannelTypeAIProxy:        "AIProxy",
	ChannelTypePaLM:           "PaLM",
	ChannelTypeAPI2GPT:        "API2GPT",
	ChannelTypeAIGC2D:         "AIGC2D",
	ChannelTypeAnthropic:      "Anthropic",
	ChannelTypeBaidu:          "Baidu",
	ChannelTypeZhipu:          "Zhipu",
	ChannelTypeAli:            "Ali",
	ChannelTypeXunfei:         "Xunfei",
	ChannelType360:            "360",
	ChannelTypeOpenRouter:     "OpenRouter",
	ChannelTypeAIProxyLibrary: "AIProxyLibrary",
	ChannelTypeFastGPT:        "FastGPT",
	ChannelTypeTencent:        "Tencent",
	ChannelTypeGemini:         "Gemini",
	ChannelTypeMoonshot:       "Moonshot",
	ChannelTypeZhipu_v4:       "ZhipuV4",
	ChannelTypePerplexity:     "Perplexity",
	ChannelTypeLingYiWanWu:    "LingYiWanWu",
	ChannelTypeAws:            "AWS",
	ChannelTypeCohere:         "Cohere",
	ChannelTypeMiniMax:        "MiniMax",
	ChannelTypeSunoAPI:        "SunoAPI",
	ChannelTypeDify:           "Dify",
	ChannelTypeJina:           "Jina",
	ChannelCloudflare:         "Cloudflare",
	ChannelTypeSiliconFlow:    "SiliconFlow",
	ChannelTypeVertexAi:       "VertexAI",
	ChannelTypeMistral:        "Mistral",
	ChannelTypeDeepSeek:       "DeepSeek",
	ChannelTypeMokaAI:         "MokaAI",
	ChannelTypeVolcEngine:     "VolcEngine",
	ChannelTypeBaiduV2:        "BaiduV2",
	ChannelTypeXinference:     "Xinference",
	ChannelTypeXai:            "XAI",
	ChannelTypeCoze:           "Coze",
	ChannelTypeKling:          "Kling",
	ChannelTypeJimeng:         "Jimeng",
	ChannelTypeVidu:           "Vidu",
	ChannelTypeSubmodel:       "Submodel",
	ChannelTypeDoubaoVideo:    "DoubaoVideo",
	ChannelTypeSora:           "Sora",
	ChannelTypeReplicate:      "Replicate",
	ChannelTypeCodex:          "ChatGPT Subscription (Codex)",
	ChannelTypeAdvancedCustom: "Advanced Custom",
	ChannelTypeSub2API:        "Sub2API",
	ChannelTypeNewAPI:         "New API",
	ChannelTypeAntigravity:    "Google Antigravity",
	ChannelTypeAgnes:          "Agnes AI",
	ChannelTypeDeepSeekWeb:    "DeepSeek Web",
	ChannelTypeAepi:           "Aepi Media",
	ChannelTypeOpenCode:       "OpenCode (Anon)",
	ChannelTypeGroq:           "Groq",
	ChannelTypeClaudeSub:      "Claude Subscription (Claude Code)",
	ChannelTypeKiloCodeAnon:   "Kilo Code (Anon)",
	ChannelTypeOHVCloudAnon:   "OHVCloud (Anon)",
	ChannelTypeOrcaRouter: "OrcaRouter",
	ChannelTypeNumes: "Numes",
	ChannelTypeSalgRouter: "SalgRouter",
	ChannelTypeFreepi: "Freepi",
	ChannelTypeSandBase: "SandBase",
	ChannelTypeWowRouter: "WowRouter",
	ChannelTypeTokenRouter: "TokenRouter",
	ChannelTypeRequesty: "Requesty AI",
	ChannelTypeNvidiaNIM: "NVIDIA NIM",
	ChannelTypeRouteway: "Routeway",
	ChannelTypePlugsky: "Plugsky",
	ChannelTypeMeganova: "Meganova.ai",
	ChannelTypePawanKrd: "Pawan.Krd",
	ChannelTypeRoutMy: "Rout.my",
	ChannelTypeExosAI: "ExosAI",
	ChannelTypeLLMAPI: "LLM API",
	ChannelTypeTrustedRouter: "TrustedRouter",
	ChannelTypeNanoGPT: "NanoGPT",
	ChannelTypeTogetherAI: "Together AI",
	ChannelTypeFireworksAI: "Fireworks AI",
	ChannelTypeCerebras: "Cerebras",
	ChannelTypeSambaNova: "SambaNova",
	ChannelTypeHyperbolic: "Hyperbolic",
	ChannelTypeNebius: "Nebius",
	ChannelTypeChutes: "Chutes",
	ChannelTypeVeniceAI: "Venice AI",
	ChannelTypeFeatherless: "Featherless",
	ChannelTypeAIMLAPI: "AIML API",
	ChannelTypePortkey: "Portkey",
	ChannelTypeHeliconeGateway: "Helicone AI Gateway",
	ChannelTypeVercelAIGateway: "Vercel AI Gateway",
	ChannelTypeOpper: "Opper",
	ChannelTypeLLM7: "LLM7.io",
	ChannelTypeGLHF: "GLHF.chat",
	ChannelTypeDeepGram: "DeepGram",
}

func GetChannelTypeName(channelType int) string {
	if name, ok := ChannelTypeNames[channelType]; ok {
		return name
	}
	return "Unknown"
}

func GetChannelBaseURL(channelType int) string {
	if channelType >= 0 && channelType < len(ChannelBaseURLs) {
		return ChannelBaseURLs[channelType]
	}
	return ""
}

type ChannelSpecialBase struct {
	ClaudeBaseURL string
	OpenAIBaseURL string
}

var ChannelSpecialBases = map[string]ChannelSpecialBase{
	"glm-coding-plan": {
		ClaudeBaseURL: "https://open.bigmodel.cn/api/anthropic",
		OpenAIBaseURL: "https://open.bigmodel.cn/api/coding/paas/v4",
	},
	"glm-coding-plan-international": {
		ClaudeBaseURL: "https://api.z.ai/api/anthropic",
		OpenAIBaseURL: "https://api.z.ai/api/coding/paas/v4",
	},
	"kimi-coding-plan": {
		ClaudeBaseURL: "https://api.kimi.com/coding",
		OpenAIBaseURL: "https://api.kimi.com/coding/v1",
	},
	"doubao-coding-plan": {
		ClaudeBaseURL: "https://ark.cn-beijing.volces.com/api/coding",
		OpenAIBaseURL: "https://ark.cn-beijing.volces.com/api/coding/v3",
	},
}
