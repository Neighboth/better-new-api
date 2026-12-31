package router

import (
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

func SetRelayRouter(router *gin.Engine) {
	// Provider callbacks use job-specific Basic auth and a bounded JSON body.
	// Keep them outside the generic relay decompressor and distribution chain.
	router.POST(relayconstant.DeepgramNativePrefix+"/v1/callbacks/:callback_token", middleware.RouteTag("callback"), middleware.GlobalAPIRateLimit(), controller.DeepgramNativeCallback)
	router.Use(middleware.CORS())
	router.Use(middleware.DecompressRequestMiddleware())
	router.Use(middleware.BodyStorageCleanup()) // 清理请求体存储
	router.Use(middleware.StatsMiddleware())
	// https://platform.openai.com/docs/api-reference/introduction
	modelsRouter := router.Group("/v1/models")
	modelsRouter.Use(middleware.RouteTag("relay"))
	// The catalogue answers anonymously when the administrator turned the key
	// requirement off; every other endpoint below keeps the token check.
	modelsRouter.Use(middleware.TokenAuthOptionalModels())
	{
		modelsRouter.GET("", func(c *gin.Context) {
			switch {
			case c.GetHeader("x-api-key") != "" && c.GetHeader("anthropic-version") != "":
				controller.ListModels(c, constant.ChannelTypeAnthropic)
			case c.GetHeader("x-goog-api-key") != "" || c.Query("key") != "": // 单独的适配
				controller.ListModels(c, constant.ChannelTypeGemini)
			default:
				controller.ListModels(c, constant.ChannelTypeOpenAI)
			}
		})

		modelsRouter.GET("/:model", func(c *gin.Context) {
			switch {
			case c.GetHeader("x-api-key") != "" && c.GetHeader("anthropic-version") != "":
				controller.RetrieveModel(c, constant.ChannelTypeAnthropic)
			default:
				controller.RetrieveModel(c, constant.ChannelTypeOpenAI)
			}
		})
	}

	geminiRouter := router.Group("/v1beta/models")
	geminiRouter.Use(middleware.RouteTag("relay"))
	geminiRouter.Use(middleware.TokenAuthOptionalModels())
	{
		geminiRouter.GET("", func(c *gin.Context) {
			controller.ListModels(c, constant.ChannelTypeGemini)
		})
	}

	geminiCompatibleRouter := router.Group("/v1beta/openai/models")
	geminiCompatibleRouter.Use(middleware.RouteTag("relay"))
	geminiCompatibleRouter.Use(middleware.TokenAuthOptionalModels())
	{
		geminiCompatibleRouter.GET("", func(c *gin.Context) {
			controller.ListModels(c, constant.ChannelTypeOpenAI)
		})
	}

	playgroundRouter := router.Group("/pg")
	playgroundRouter.Use(middleware.RouteTag("relay"))
	playgroundRouter.Use(middleware.SystemPerformanceCheck())
	playgroundRouter.Use(middleware.UserAuth(), middleware.WalletTransferGuard(), middleware.Distribute())
	{
		playgroundRouter.POST("/chat/completions", controller.Playground)
		playgroundRouter.POST("/images/generations", controller.PlaygroundImages)
		playgroundRouter.POST("/videos/generations", controller.PlaygroundVideo)
	}

	// Playground tools that do not relay to a model channel: the web search of
	// the playground runs against the SearXNG instance of the installation.
	playgroundToolsRouter := router.Group("/pg")
	playgroundToolsRouter.Use(middleware.RouteTag("relay"))
	playgroundToolsRouter.Use(middleware.UserAuth())
	{
		playgroundToolsRouter.POST("/web-search", controller.PlaygroundWebSearch)
		playgroundToolsRouter.POST("/fetch-webpage", controller.PlaygroundFetchWebpage)
	}
	router.GET(relayconstant.DeepgramNativePrefix+"/v1/jobs/:job_id", middleware.RouteTag("api"), middleware.GlobalAPIRateLimit(), middleware.TokenAuth(), controller.GetDeepgramAsyncJob)
	deepgram := router.Group(relayconstant.DeepgramNativePrefix, middleware.RouteTag("relay"), middleware.SystemPerformanceCheck(), middleware.TokenAuth(), middleware.ModelRequestRateLimit(), middleware.Distribute())
	deepgramRelay := func(c *gin.Context) { controller.Relay(c, relaycommon.RelayFormatDeepgramNative) }
	deepgram.POST(relayconstant.DeepgramNativeReadV1, deepgramRelay)
	deepgram.POST(relayconstant.DeepgramNativeListenV1, deepgramRelay)
	deepgram.POST(relayconstant.DeepgramNativeSpeakV1, deepgramRelay)
	deepgram.GET(relayconstant.DeepgramNativeListenV1, deepgramRelay)
	deepgram.GET(relayconstant.DeepgramNativeListenV2, deepgramRelay)
	deepgram.GET(relayconstant.DeepgramNativeSpeakV1, deepgramRelay)
	deepgram.GET(relayconstant.DeepgramNativeSpeakV2, deepgramRelay)
	deepgram.GET(relayconstant.DeepgramNativeAgentV1, deepgramRelay)

	relayV1Router := router.Group("/v1")
	relayV1Router.Use(middleware.RouteTag("relay"))
	relayV1Router.Use(middleware.SystemPerformanceCheck())
	relayV1Router.Use(middleware.TokenAuthOrAnonymousAPI())
	relayV1Router.Use(middleware.ModelRequestRateLimit())
	{
		// Fine-tuning jobs (OpenAI-compatible, gated by model_deployment.fine_tuning.enabled)
		fineTuningRouter := relayV1Router.Group("/fine_tuning")
		{
			fineTuningRouter.POST("/jobs", controller.CreateFineTuningJob)
			fineTuningRouter.GET("/jobs", controller.ListFineTuningJobs)
			fineTuningRouter.GET("/jobs/:fine_tuning_job_id", controller.RetrieveFineTuningJob)
			fineTuningRouter.POST("/jobs/:fine_tuning_job_id/cancel", controller.CancelFineTuningJob)
		}

		// Native Batch API & Files API (OpenAI-compatible, native upstream forwarding + local async fallback)
		filesRouter := relayV1Router.Group("/files")
		{
			filesRouter.GET("", controller.ListBatchFiles)
			filesRouter.POST("", controller.UploadBatchFile)
			filesRouter.GET("/:id", controller.RetrieveBatchFile)
			filesRouter.GET("/:id/content", controller.RetrieveBatchFileContent)
			filesRouter.DELETE("/:id", controller.DeleteBatchFile)
		}
		batchesRouter := relayV1Router.Group("/batches")
		{
			batchesRouter.POST("", controller.CreateBatch)
			batchesRouter.GET("", controller.ListBatches)
			batchesRouter.GET("/:batch_id", controller.RetrieveBatch)
			batchesRouter.POST("/:batch_id/cancel", controller.CancelBatch)
		}
	}
	{
		// WebSocket 路由（统一到 Relay）
		wsRouter := relayV1Router.Group("")
		wsRouter.Use(middleware.Distribute())
		wsRouter.GET("/realtime", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIRealtime)
		})
	}
	{
		wsRootRouter := router.Group("")
		wsRootRouter.Use(middleware.RouteTag("relay"))
		wsRootRouter.Use(middleware.SystemPerformanceCheck())
		wsRootRouter.Use(middleware.TokenAuth())
		wsRootRouter.Use(middleware.ModelRequestRateLimit())
		// The clients of the live protocol of Gemini put the model into the
		// setup message, the connection is opened before the channel of the
		// request is chosen.
		wsRootRouter.Use(middleware.RealtimeModelFromSetup())
		wsRootRouter.Use(middleware.Distribute())
		wsRootRouter.GET("/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIRealtime)
		})
	}
	{
		//http router
		httpRouter := relayV1Router.Group("")
		httpRouter.Use(middleware.Distribute())

		// claude related routes
		httpRouter.POST("/messages", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatClaude)
		})

		// chat related routes
		httpRouter.POST("/completions", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAI)
		})
		httpRouter.POST("/chat/completions", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAI)
		})

		// response related routes
		httpRouter.POST("/responses", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIResponses)
		})
		httpRouter.POST("/responses/compact", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIResponsesCompaction)
		})

		// alpha search related routes (Codex standalone web search)
		httpRouter.POST("/alpha/search", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAlphaSearch)
		})

		// image, video & 3d related routes
		httpRouter.POST("/edits", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})
		httpRouter.POST("/images/generations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})
		httpRouter.POST("/images/edits", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})
		httpRouter.POST("/images/variations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})
		httpRouter.POST("/videos/generations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})
		httpRouter.POST("/3d/generations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIImage)
		})

		// embedding related routes
		httpRouter.POST("/embeddings", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatEmbedding)
		})

		// audio related routes
		httpRouter.POST("/audio/transcriptions", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})
		httpRouter.POST("/audio/translations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})
		httpRouter.POST("/audio/speech", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})
		httpRouter.POST("/speech", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})

		// rerank related routes
		httpRouter.POST("/rerank", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatRerank)
		})

		// gemini relay routes
		httpRouter.POST("/engines/:model/embeddings", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatGemini)
		})
		httpRouter.POST("/models/*path", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatGemini)
		})

		// other relay routes
		httpRouter.POST("/moderations", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAI)
		})

		// not implemented
		httpRouter.POST("/fine-tunes", controller.RelayNotImplemented)
		httpRouter.GET("/fine-tunes", controller.RelayNotImplemented)
		httpRouter.GET("/fine-tunes/:id", controller.RelayNotImplemented)
		httpRouter.POST("/fine-tunes/:id/cancel", controller.RelayNotImplemented)
		httpRouter.GET("/fine-tunes/:id/events", controller.RelayNotImplemented)
		httpRouter.DELETE("/models/:model", controller.RelayNotImplemented)
	}

	relayMjRouter := router.Group("/mj")
	relayMjRouter.Use(middleware.RouteTag("relay"))
	relayMjRouter.Use(middleware.SystemPerformanceCheck())
	registerMjRouterGroup(relayMjRouter)

	relayMjModeRouter := router.Group("/:mode/mj")
	relayMjModeRouter.Use(middleware.RouteTag("relay"))
	relayMjModeRouter.Use(middleware.SystemPerformanceCheck())
	registerMjRouterGroup(relayMjModeRouter)
	//relayMjRouter.Use()

	relaySunoRouter := router.Group("/suno")
	relaySunoRouter.Use(middleware.RouteTag("relay"))
	relaySunoRouter.Use(middleware.SystemPerformanceCheck())
	relaySunoRouter.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		relaySunoRouter.POST("/submit/:action", controller.RelayTask)
		relaySunoRouter.POST("/fetch", controller.RelayTaskFetch)
		relaySunoRouter.GET("/fetch/:id", controller.RelayTaskFetch)
	}

	relayGeminiRouter := router.Group("/v1beta")
	relayGeminiRouter.Use(middleware.RouteTag("relay"))
	relayGeminiRouter.Use(middleware.SystemPerformanceCheck())
	relayGeminiRouter.Use(middleware.TokenAuth())
	relayGeminiRouter.Use(middleware.ModelRequestRateLimit())
	relayGeminiRouter.Use(middleware.Distribute())
	{
		// Gemini API 路径格式: /v1beta/models/{model_name}:{action}
		relayGeminiRouter.POST("/models/*path", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatGemini)
		})
	}

	relayRootAudioRouter := router.Group("")
	relayRootAudioRouter.Use(middleware.RouteTag("relay"))
	relayRootAudioRouter.Use(middleware.SystemPerformanceCheck())
	relayRootAudioRouter.Use(middleware.TokenAuth())
	relayRootAudioRouter.Use(middleware.ModelRequestRateLimit())
	relayRootAudioRouter.Use(middleware.Distribute())
	{
		relayRootAudioRouter.POST("/speech", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})
		relayRootAudioRouter.POST("/audio/speech", func(c *gin.Context) {
			controller.Relay(c, types.RelayFormatOpenAIAudio)
		})
	}
}

func registerMjRouterGroup(relayMjRouter *gin.RouterGroup) {
	relayMjRouter.GET("/image/:id", relay.RelayMidjourneyImage)
	relayMjRouter.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		relayMjRouter.POST("/submit/action", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/shorten", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/modal", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/imagine", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/change", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/simple-change", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/describe", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/blend", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/edits", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/video", controller.RelayMidjourney)
		//relayMjRouter.POST("/notify", controller.RelayMidjourney)
		relayMjRouter.GET("/task/:id/fetch", controller.RelayMidjourney)
		relayMjRouter.GET("/task/:id/image-seed", controller.RelayMidjourney)
		relayMjRouter.POST("/task/list-by-condition", controller.RelayMidjourney)
		relayMjRouter.POST("/insight-face/swap", controller.RelayMidjourney)
		relayMjRouter.POST("/submit/upload-discord-images", controller.RelayMidjourney)
	}
}
