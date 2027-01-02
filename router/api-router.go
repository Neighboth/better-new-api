package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"

	// Import oauth package to register providers via init()
	_ "github.com/QuantumNous/new-api/oauth"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	apiRouter := router.Group("/api")
	apiRouter.Use(middleware.RouteTag("api"))
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression,
		gzip.WithExcludedPaths([]string{
			"/api/media/cache",
			"/api/media/probe",
		}),
		gzip.WithExcludedPathsRegexs([]string{`^/api/user/[^/]+/archive$`}),
		gzip.WithExcludedExtensions([]string{
			".mp4", ".webm", ".mov", ".mkv", ".avi", ".ts", ".m4v", ".mp3", ".wav", ".ogg",
		}),
	))
	apiRouter.Use(middleware.BodyStorageCleanup()) // 清理请求体存储
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	anonymousRequestBodyLimit := middleware.AnonymousRequestBodyLimit()
	{
		apiRouter.GET("/wallet-holds", middleware.RootAuth(), controller.GetOpenWalletHolds)
		apiRouter.POST("/wallet-holds/:id/resolve", middleware.RootAuth(), controller.ResolveWalletHold)
		apiRouter.POST("/wallet-holds/:id/byog-finalize", middleware.RootAuth(), controller.FinalizeByogWalletHold)
		apiRouter.POST("/wallet-holds/:id/midjourney-finalize", middleware.RootAuth(), controller.FinalizeMidjourneyWalletHold)
		apiRouter.GET("/setup", controller.GetSetup)
		apiRouter.POST("/setup", anonymousRequestBodyLimit, controller.PostSetup)
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/currency/rates", controller.GetExchangeRates)
		apiRouter.GET("/uptime/status", controller.GetUptimeKumaStatus)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/status/test", middleware.AdminAuth(), controller.TestStatus)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/user-agreement", controller.GetUserAgreement)
		apiRouter.GET("/privacy-policy", controller.GetPrivacyPolicy)
		apiRouter.GET("/about", controller.GetAbout)
		//apiRouter.GET("/midjourney", controller.GetMidjourney)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		apiRouter.GET("/home_page_content/raw", controller.GetHomePageContentRaw)
		apiRouter.GET("/pricing", middleware.HeaderNavModuleAuth("pricing"), controller.GetPricing)
		apiRouter.GET("/artificial-analysis/model", controller.GetArtificialAnalysisModel)
		apiRouter.GET("/model/telemetry", middleware.HeaderNavModulePublicOrUserAuth("pricing"), controller.GetModelTelemetry)
		apiRouter.GET("/model/status", middleware.HeaderNavModulePublicOrUserAuth("pricing"), controller.GetModelOfficialStatus)
		// The catalogue and component picker belong to the model editor, which
		// remains accessible to authorized admins even with pricing disabled.
		statusEditor := apiRouter.Group("/model/status", middleware.AdminAuth(), middleware.RequirePermission(authz.ModelRead))
		statusEditor.GET("/providers", controller.GetOfficialStatusProviders)
		statusEditor.GET("/components", controller.GetOfficialStatusComponents)
		perfMetricsRoute := apiRouter.Group("/perf-metrics")
		perfMetricsRoute.Use(middleware.HeaderNavModulePublicOrUserAuth("pricing"))
		{
			perfMetricsRoute.GET("/summary", controller.GetPerfMetricsSummary)
			perfMetricsRoute.GET("", controller.GetPerfMetrics)
			perfMetricsRoute.DELETE("", middleware.RootAuth(), controller.ResetPerfMetrics)
		}
		apiRouter.GET("/rankings", middleware.HeaderNavModuleAuth("rankings"), controller.GetRankings)
		apiRouter.GET("/verification", middleware.PublicAuthRateLimit("mail"), middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), middleware.PublicMailRecipientRateLimit(), controller.SendEmailVerification)
		apiRouter.GET("/reset_password", middleware.PublicAuthRateLimit("mail"), middleware.CriticalRateLimit(), middleware.TurnstileCheck(), middleware.PublicMailRecipientRateLimit(), controller.SendPasswordResetEmail)
		apiRouter.GET("/captcha/image", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), controller.GetImageCaptcha)
		apiRouter.GET("/captcha/altcha", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetAltchaChallenge)
		apiRouter.GET("/legal", controller.GetLegalContent)
		apiRouter.POST("/public/utm/track", anonymousRequestBodyLimit, middleware.GlobalWebRateLimit(), controller.PublicTrackUTMCampaign)
		apiRouter.POST("/public/heartbeat", anonymousRequestBodyLimit, middleware.TryUserAuth(), controller.PublicHeartbeat)
		apiRouter.GET("/public/subscription/plans", controller.GetPublicSubscriptionPlans)

		// Public blog (read) + member interactions + admin management
		blogRoute := apiRouter.Group("/blog")
		{
			blogRoute.GET("/posts", controller.GetBlogPosts)
			blogRoute.GET("/ads", middleware.TryUserAuth(), controller.GetAdsStatus)
			blogRoute.POST("/ads/impressions", controller.TrackAdImpression)
			blogRoute.OPTIONS("/proxy", controller.BlogProxyOptions)
			blogRoute.GET("/proxy", middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.HEAD("/proxy", middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.DELETE("/proxy", middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.POST("/proxy", anonymousRequestBodyLimit, middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.PUT("/proxy", anonymousRequestBodyLimit, middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.PATCH("/proxy", anonymousRequestBodyLimit, middleware.BlogProxyRateLimit(), controller.BlogProxy)
			blogRoute.GET("/posts/:id", middleware.TryUserAuth(), controller.GetBlogPost)
			blogUserRoute := blogRoute.Group("/")
			blogUserRoute.Use(middleware.UserAuth())
			{
				blogUserRoute.POST("/posts/:id/comments", controller.CreateBlogComment)
				blogUserRoute.DELETE("/posts/:id/comments/:commentId", controller.DeleteBlogComment)
				blogUserRoute.POST("/posts/:id/reactions", controller.ReactBlog)
				blogUserRoute.POST("/posts/:id/comments/:commentId/reactions", controller.ReactBlog)
			}
			blogAdminRoute := blogRoute.Group("/manage")
			blogAdminRoute.Use(middleware.AdminAuth())
			{
				blogAdminRoute.POST("/preview-grant", anonymousRequestBodyLimit, middleware.RequirePermission(authz.BlogWrite), middleware.BlogProxyRateLimit(), controller.BlogProxyPreviewGrant)
				blogAdminRoute.GET("/settings", middleware.RequirePermission(authz.BlogRead), controller.GetBlogSettings)
				blogAdminRoute.PUT("/settings", middleware.RequirePermission(authz.BlogWrite), controller.UpdateBlogSettings)
				blogAdminRoute.GET("/posts", middleware.RequirePermission(authz.BlogRead), controller.GetAllBlogPosts)
				blogAdminRoute.POST("/posts", middleware.RequirePermission(authz.BlogWrite), controller.CreateBlogPost)
				blogAdminRoute.PUT("/posts/:id", middleware.RequirePermission(authz.BlogWrite), controller.UpdateBlogPost)
				blogAdminRoute.DELETE("/posts/:id", middleware.RequirePermission(authz.BlogWrite), controller.DeleteBlogPost)
				blogAdminRoute.GET("/ads/stats", middleware.RequirePermission(authz.BlogRead), controller.GetAdImpressionStats)
				blogAdminRoute.DELETE("/ads/stats/clear", middleware.RequirePermission(authz.BlogWrite), controller.ClearAdImpressionStats)
				blogAdminRoute.GET("/ads/impressions.csv", middleware.RequirePermission(authz.BlogRead), controller.DownloadAdImpressionsCSV)
				blogAdminRoute.POST("/ads/upload", middleware.RequirePermission(authz.BlogWrite), controller.UploadAdImage)
			}
		}
		apiRouter.POST("/user/reset", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ResetPassword)
		// OAuth routes - specific routes must come before :provider wildcard
		apiRouter.POST("/oauth/state", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), anonymousRequestBodyLimit, controller.GenerateOAuthCode)
		apiRouter.POST("/oauth/email/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.EmailBind)
		apiRouter.POST("/oauth/discord/bind-code", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.BindDiscordLinkCode)
		// Non-standard OAuth (WeChat, Telegram) - keep original routes
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.WeChatAuth)
		apiRouter.POST("/oauth/wechat/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.WeChatBind)
		apiRouter.GET("/oauth/telegram/login", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLogin)
		apiRouter.POST("/oauth/telegram/bind/start", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramBindStart)
		apiRouter.GET("/oauth/telegram/bind/:flow_token", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramBind)
		// Standard OAuth providers (GitHub, Discord, OIDC, LinuxDO) - unified route
		apiRouter.GET("/oauth/:provider", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), controller.HandleOAuth)
		apiRouter.GET("/ratio_config", middleware.CriticalRateLimit(), controller.GetRatioConfig)

		apiRouter.POST("/stripe/webhook", anonymousRequestBodyLimit, controller.StripeWebhook)
		apiRouter.POST("/creem/webhook", anonymousRequestBodyLimit, controller.CreemWebhook)
		apiRouter.POST("/waffo/webhook", anonymousRequestBodyLimit, controller.WaffoWebhook)
		// :env separates test vs prod URLs so the operator can register each
		// in Pancake's matching webhook slot; handler enforces env match.
		apiRouter.POST("/waffo-pancake/webhook/:env", anonymousRequestBodyLimit, controller.WaffoPancakeWebhook)

		// Universal secure verification routes
		apiRouter.POST("/verify", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.UniversalVerify)
		apiRouter.GET("/test-media/:id", controller.GetChannelTestMedia)
		apiRouter.GET("/media/cache", controller.GetCachedMedia)
		apiRouter.GET("/media/probe", controller.ProbeMediaInfo)
		apiRouter.POST("/media/cache", controller.PreCacheMedia)
		apiRouter.DELETE("/media/cache", controller.DeleteCachedMedia)
		apiRouter.GET("/media/storage", middleware.UserAuth(), controller.GetVideoStorageStats)
		apiRouter.DELETE("/media/storage", middleware.UserAuth(), controller.DeleteOldestVideoAssets)
		apiRouter.DELETE("/media/file", middleware.UserAuth(), controller.DeleteMediaFile)
		apiRouter.POST("/studio/references", middleware.UserAuth(), controller.UploadStudioReference)
		apiRouter.GET("/studio/items", middleware.UserAuth(), controller.GetStudioItems)
		apiRouter.PUT("/studio/items", middleware.UserAuth(), controller.PutStudioItems)
		apiRouter.DELETE("/studio/items/:id", middleware.UserAuth(), controller.DeleteStudioItem)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/auth/refresh", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.RefreshAuth)
			userRoute.POST("/auth/logout", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.AuthLogout)
			userRoute.POST("/register", middleware.PublicAuthRateLimit("register"), middleware.CriticalRateLimit(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Register)
			userRoute.POST("/login", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Login)
			userRoute.POST("/login/2fa", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.Verify2FALogin)
			userRoute.POST("/passkey/login/begin", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginBegin)
			userRoute.POST("/passkey/login/finish", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginFinish)
			//userRoute.POST("/tokenlog", middleware.CriticalRateLimit(), controller.TokenLog)
			userRoute.POST("/epay/notify", anonymousRequestBodyLimit, controller.EpayNotify)
			userRoute.GET("/epay/notify", controller.EpayNotify)
			userRoute.POST("/shopier/notify", anonymousRequestBodyLimit, controller.ShopierNotify)
			userRoute.GET("/shopier/notify", controller.ShopierNotify)
			userRoute.POST("/paytr/notify", anonymousRequestBodyLimit, controller.PayTRNotify)
			userRoute.GET("/paypal/capture", controller.PayPalCapture)
			userRoute.POST("/paypal/capture", anonymousRequestBodyLimit, controller.PayPalCapture)
			userRoute.POST("/iyzico/callback", anonymousRequestBodyLimit, controller.IyzicoCallback)
			userRoute.GET("/iyzico/callback", controller.IyzicoCallback)
			userRoute.POST("/shopify/webhook", anonymousRequestBodyLimit, controller.ShopifyWebhook)
			userRoute.GET("/groups", controller.GetUserGroups)
			// The unsubscribe of the announcements of the installation. The
			// mailbox providers send the one click POST of RFC 8058 without a
			// session and the reader of the message opens the link of the body
			// before the account is signed in.
			userRoute.GET("/unsubscribe", controller.Unsubscribe)
			userRoute.POST("/unsubscribe", controller.Unsubscribe)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.UserAuth())
			{
				selfRoute.GET("/sessions", middleware.DisableCache(), controller.GetLoginSessions)
				selfRoute.DELETE("/sessions/:sid", middleware.DisableCache(), controller.DeleteLoginSession)
				selfRoute.POST("/sessions/revoke-others", middleware.DisableCache(), controller.RevokeOtherLoginSessions)
				selfRoute.GET("/self/groups", controller.GetUserGroups)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.GET("/self/referrals", middleware.DisableCache(), controller.GetReferralSummary)
				selfRoute.GET("/self/referrals/invitees", middleware.DisableCache(), controller.GetReferralInvitees)
				selfRoute.GET("/models", controller.GetUserModels)
				selfRoute.PUT("/self", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.UpdateSelf)
				selfRoute.POST("/avatar/upload", controller.UploadAvatar)
				selfRoute.DELETE("/self", controller.DeleteSelf)
				selfRoute.GET("/token", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), middleware.DisableCache(), controller.GenerateAccessToken)
				selfRoute.GET("/passkey", controller.PasskeyStatus)
				selfRoute.POST("/passkey/register/begin", middleware.DisableCache(), controller.PasskeyRegisterBegin)
				selfRoute.POST("/passkey/register/finish", middleware.DisableCache(), controller.PasskeyRegisterFinish)
				selfRoute.POST("/passkey/verify/begin", middleware.DisableCache(), controller.PasskeyVerifyBegin)
				selfRoute.POST("/passkey/verify/finish", middleware.DisableCache(), controller.PasskeyVerifyFinish)
				selfRoute.DELETE("/passkey", middleware.DisableCache(), controller.PasskeyDelete)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.GET("/topup/info", controller.GetTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				selfRoute.DELETE("/topup/self/stale", controller.CleanupSelfStaleTopUps)
				selfRoute.GET("/balance-packages", controller.GetUserBalancePackages)
				selfRoute.POST("/topup", middleware.CriticalRateLimit(), controller.TopUp)
				selfRoute.POST("/pay", middleware.CriticalRateLimit(), controller.RequestEpay)
				selfRoute.POST("/shopier/pay", middleware.CriticalRateLimit(), controller.RequestShopier)
				selfRoute.POST("/paytr/pay", middleware.CriticalRateLimit(), controller.RequestPayTR)
				selfRoute.POST("/paypal/pay", middleware.CriticalRateLimit(), controller.RequestPayPal)
				selfRoute.POST("/iyzico/pay", middleware.CriticalRateLimit(), controller.RequestIyzico)
				selfRoute.POST("/shopify/pay", middleware.CriticalRateLimit(), controller.RequestShopify)
				selfRoute.POST("/billing_priority", controller.UpdateBillingPriority)
				selfRoute.PUT("/billing_priority", controller.UpdateBillingPriority)
				selfRoute.POST("/amount", controller.RequestAmount)
				selfRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.RequestStripePay)
				selfRoute.POST("/stripe/amount", controller.RequestStripeAmount)
				selfRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.RequestCreemPay)
				selfRoute.POST("/waffo/amount", controller.RequestWaffoAmount)
				selfRoute.POST("/waffo/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPay)
				selfRoute.POST("/waffo-pancake/amount", controller.RequestWaffoPancakeAmount)
				selfRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), controller.RequestWaffoPancakePay)
				selfRoute.POST("/crypto/deposit", middleware.CriticalRateLimit(), controller.CreateCryptoDeposit)
				selfRoute.POST("/crypto/deposit/submit-tx", middleware.CriticalRateLimit(), controller.SubmitCryptoTxHash)
				selfRoute.GET("/crypto/deposits", controller.GetUserCryptoDeposits)
				selfRoute.POST("/aff_transfer", middleware.UserCriticalRateLimit("aff-transfer"), controller.TransferAffQuota)
				selfRoute.PUT("/setting", controller.UpdateUserSetting)
				selfRoute.GET("/rate_limit", controller.GetUserRateLimit)
				selfRoute.GET("/model_aliases", controller.ListUserModelAliases)
				selfRoute.POST("/model_aliases", controller.CreateUserModelAlias)
				selfRoute.PUT("/model_aliases/:id", controller.UpdateUserModelAlias)
				selfRoute.DELETE("/model_aliases/:id", controller.DeleteUserModelAlias)
				selfRoute.GET("/fine_tuning/jobs", controller.UserListFineTuningJobs)
				selfRoute.POST("/fine_tuning/jobs", controller.UserCreateFineTuningJob)
				selfRoute.PUT("/fine_tuning/jobs/:job_id", controller.UserUpdateFineTuningJob)
				selfRoute.POST("/fine_tuning/upload_model", controller.UserUploadStagedFineTuningModel)
				selfRoute.DELETE("/fine_tuning/staged_model/:upload_id", controller.UserDeleteStagedFineTuningModel)
				selfRoute.POST("/fine_tuning/jobs/:job_id/cancel", controller.UserCancelFineTuningJob)
				selfRoute.GET("/fine_tuning/jobs/:job_id/logs", controller.UserGetFineTuningJobLogs)
				selfRoute.POST("/fine_tuning/jobs/:job_id/download_ticket", controller.UserCreateFineTuningDownloadTicket)
				selfRoute.GET("/fine_tuning/jobs/:job_id/export_gguf", controller.UserGetFineTuningGGUFExports)
				selfRoute.POST("/fine_tuning/jobs/:job_id/export_gguf", controller.UserExportFineTuningGGUF)
				selfRoute.GET("/fine_tuning/jobs/:job_id/download", controller.UserDownloadFineTuningModel)
				selfRoute.POST("/fine_tuning/jobs/:job_id/serve/start", controller.UserStartFineTuningServing)
				selfRoute.POST("/fine_tuning/jobs/:job_id/serve/stop", controller.UserStopFineTuningServing)
				selfRoute.DELETE("/fine_tuning/jobs/:job_id", controller.UserDeleteFineTuningJob)
				selfRoute.GET("/fine_tuning/hf/search", controller.SearchHuggingFaceModels)
				selfRoute.GET("/fine_tuning/hf/files", controller.GetHuggingFaceModelFiles)
				selfRoute.GET("/fine_tuning/check_model", controller.UserCheckFineTuningModel)
				selfRoute.GET("/studio/discord-gate/status", controller.GetStudioDiscordGateStatus)

				// 2FA routes
				selfRoute.GET("/2fa/status", controller.Get2FAStatus)
				selfRoute.POST("/2fa/setup", middleware.DisableCache(), controller.Setup2FA)
				selfRoute.POST("/2fa/enable", middleware.DisableCache(), controller.Enable2FA)
				selfRoute.POST("/2fa/disable", middleware.DisableCache(), controller.Disable2FA)
				selfRoute.POST("/2fa/backup_codes", middleware.DisableCache(), controller.RegenerateBackupCodes)

				// Check-in routes
				selfRoute.GET("/checkin", controller.GetCheckinStatus)
				selfRoute.POST("/checkin", middleware.TurnstileCheck(), controller.DoCheckin)

				// Custom OAuth bindings
				selfRoute.GET("/oauth/bindings", controller.GetUserOAuthBindings)
				selfRoute.DELETE("/oauth/bindings/:provider_id", controller.UnbindCustomOAuth)
				selfRoute.DELETE("/bindings/:binding_type", controller.ClearSelfUserBinding)
				selfRoute.POST("/heartbeat", controller.UserHeartbeat)
				selfRoute.GET("/self/warnings", controller.GetSelfWarnings)
				selfRoute.POST("/self/warnings/:id/acknowledge", controller.AcknowledgeSelfWarning)
			}

			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.AdminAuth())
			{
				adminRoute.GET("/", middleware.RequirePermission(authz.UserRead), controller.GetAllUsers)
				adminRoute.GET("/topup", middleware.RequirePermission(authz.UserRead), controller.GetAllTopUps)
				adminRoute.DELETE("/topup/stale", middleware.RequirePermission(authz.UserWrite), controller.CleanupStaleTopUps)
				adminRoute.POST("/topup/complete", middleware.RequirePermission(authz.UserWrite), controller.AdminCompleteTopUp)
				adminRoute.GET("/search", middleware.RequirePermission(authz.UserRead), controller.SearchUsers)
				adminRoute.GET("/:id/oauth/bindings", middleware.RequirePermission(authz.UserRead), controller.GetUserOAuthBindingsByAdmin)
				adminRoute.DELETE("/:id/oauth/bindings/:provider_id", middleware.RequirePermission(authz.UserWrite), controller.UnbindCustomOAuthByAdmin)
				adminRoute.DELETE("/:id/bindings/:binding_type", middleware.RequirePermission(authz.UserWrite), controller.AdminClearUserBinding)
				// The channel and model blocklist of a user belongs to the
				// administrator: it hides a channel or a model from one
				// account and the user cannot lift it.
				adminRoute.GET("/:id/blocklist", middleware.RequirePermission(authz.UserRead), controller.GetUserBlocklist)
				adminRoute.PUT("/:id/blocklist", middleware.RequirePermission(authz.UserWrite), controller.UpdateUserBlocklist)
				adminRoute.GET("/:id/detail", middleware.RequirePermission(authz.UserRead), controller.GetUserDetail)
				adminRoute.GET("/:id/archive", middleware.DisableCache(), middleware.RequirePermission(authz.UserRead), middleware.RequirePermission(authz.LogRead), controller.DownloadUserArchive)
				adminRoute.GET("/:id/logs", middleware.RequirePermission(authz.UserRead), controller.GetUserDetailLogs)
				adminRoute.POST("/:id/tokens", middleware.RequirePermission(authz.UserWrite), controller.AdminUserTokenAccess(controller.AddToken))
				adminRoute.GET("/:id/tokens/options/models", middleware.RequirePermission(authz.UserRead), controller.AdminUserTokenAccess(controller.GetUserModels))
				adminRoute.GET("/:id/tokens/options/groups", middleware.RequirePermission(authz.UserRead), controller.AdminUserTokenAccess(controller.GetUserGroups))
				adminRoute.GET("/:id/tokens/options/auto-groups", middleware.RequirePermission(authz.UserRead), controller.AdminUserTokenAccess(controller.GetTokenAutoGroups))
				adminRoute.GET("/:id/tokens/:token_id", middleware.DisableCache(), middleware.RequirePermission(authz.UserRead), controller.AdminUserTokenAccess(controller.GetToken))
				adminRoute.POST("/:id/tokens/:token_id/key", middleware.DisableCache(), middleware.RequirePermission(authz.UserWrite), controller.AdminUserTokenAccess(controller.GetTokenKey))
				adminRoute.PUT("/:id/tokens", middleware.RequirePermission(authz.UserWrite), controller.AdminUserTokenAccess(controller.UpdateToken))
				adminRoute.GET("/:id/tokens", middleware.RequirePermission(authz.UserRead), controller.GetUserDetailTokens)
				adminRoute.PUT("/:id/tokens/:token_id", middleware.RequirePermission(authz.UserWrite), controller.UpdateUserDetailToken)
				adminRoute.DELETE("/:id/tokens/:token_id", middleware.RequirePermission(authz.UserWrite), controller.DeleteUserDetailToken)
				adminRoute.GET("/:id/warnings", middleware.RequirePermission(authz.UserRead), controller.GetUserWarnings)
				adminRoute.DELETE("/:id/warnings/:warning_id", middleware.RequirePermission(authz.UserWrite), controller.DeleteUserWarning)
				adminRoute.POST("/:id/ban", middleware.RequirePermission(authz.UserWrite), controller.BanUser)
				adminRoute.POST("/:id/unban", middleware.RequirePermission(authz.UserWrite), controller.UnbanUser)
				adminRoute.POST("/:id/suspend", middleware.RequirePermission(authz.UserWrite), controller.SuspendUser)
				adminRoute.POST("/:id/unsuspend", middleware.RequirePermission(authz.UserWrite), controller.UnsuspendUser)
				adminRoute.POST("/:id/warn", middleware.RequirePermission(authz.UserWrite), controller.WarnUser)
				adminRoute.GET("/:id", middleware.RequirePermission(authz.UserRead), controller.GetUser)
				adminRoute.POST("/", middleware.RequirePermission(authz.UserWrite), controller.CreateUser)
				adminRoute.POST("/manage", controller.ManageUser)
				adminRoute.PUT("/", middleware.RequirePermission(authz.UserWrite), controller.UpdateUser)
				adminRoute.DELETE("/:id", middleware.RequirePermission(authz.UserDelete), controller.DeleteUser)
				adminRoute.DELETE("/:id/reset_passkey", middleware.RequirePermission(authz.UserWrite), controller.AdminResetPasskey)

				// Admin 2FA routes
				adminRoute.GET("/2fa/stats", middleware.RequirePermission(authz.UserRead), controller.Admin2FAStats)
				adminRoute.DELETE("/:id/2fa", middleware.RequirePermission(authz.UserWrite), controller.AdminDisable2FA)

				// Mail of the administrator. The audience and the search read
				// the users, the message is written with the permission of the
				// users as well: a message to the users of the installation is
				// a change of their state.
				adminRoute.GET("/mail/audience", middleware.RequirePermission(authz.UserRead), controller.GetMailAudience)
				adminRoute.GET("/mail/recipients", middleware.RequirePermission(authz.UserRead), controller.SearchMailRecipients)
				adminRoute.GET("/mail/status", middleware.RequirePermission(authz.UserRead), controller.GetMailStatus)
				adminRoute.GET("/mail/deliverability", middleware.RequirePermission(authz.UserRead), controller.GetMailDeliverability)
				adminRoute.GET("/mail/campaigns", middleware.RequirePermission(authz.UserRead), controller.ListMailCampaigns)
				adminRoute.GET("/mail/campaigns/:id", middleware.RequirePermission(authz.UserRead), controller.GetMailCampaign)
				adminRoute.POST("/mail/send", middleware.RequirePermission(authz.UserWrite), controller.SendMailCampaign)
				adminRoute.POST("/mail/campaigns/:id/stop", middleware.RequirePermission(authz.UserWrite), controller.StopMailCampaign)
				adminRoute.POST("/mail/image", middleware.RequirePermission(authz.UserWrite), controller.UploadMailImage)
			}
		}

		cryptoAdminRoute := apiRouter.Group("/admin")
		cryptoAdminRoute.Use(middleware.AdminAuth())
		{
			cryptoAdminRoute.GET("/crypto/deposits", controller.GetAdminCryptoDeposits)
			cryptoAdminRoute.POST("/crypto/deposit/:id/approve", controller.ApproveCryptoDeposit)
			cryptoAdminRoute.POST("/crypto/deposit/:id/reject", controller.RejectCryptoDeposit)
			cryptoAdminRoute.GET("/suspicious_events", middleware.RequirePermission(authz.UserRead), controller.GetSuspiciousEvents)
			cryptoAdminRoute.GET("/suspicious_events/ip_clusters", middleware.RequirePermission(authz.UserRead), controller.GetSuspiciousIPClusters)
			cryptoAdminRoute.POST("/suspicious_events/ip_clusters/action", middleware.RequirePermission(authz.UserWrite), controller.ApplySuspiciousClusterAction)
			cryptoAdminRoute.PUT("/suspicious_events/:id/status", middleware.RequirePermission(authz.UserWrite), controller.UpdateSuspiciousEventStatus)
			cryptoAdminRoute.GET("/banned-ips", middleware.RequirePermission(authz.UserRead), controller.GetBannedIPs)
			cryptoAdminRoute.POST("/banned-ips", middleware.RequirePermission(authz.UserWrite), controller.AddBannedIP)
			cryptoAdminRoute.DELETE("/banned-ips/:id", middleware.RequirePermission(authz.UserWrite), controller.DeleteBannedIP)
			cryptoAdminRoute.GET("/banned-ips/appeals", middleware.RequirePermission(authz.UserRead), controller.GetIPBanAppeals)
			cryptoAdminRoute.POST("/banned-ips/appeals/:id/approve", middleware.RequirePermission(authz.UserWrite), controller.ApproveIPBanAppeal)
			cryptoAdminRoute.POST("/banned-ips/appeals/:id/reject", middleware.RequirePermission(authz.UserWrite), controller.RejectIPBanAppeal)
			cryptoAdminRoute.GET("/utm/campaigns", controller.AdminListUTMCampaigns)
			cryptoAdminRoute.DELETE("/utm/campaigns/:id", controller.AdminDeleteUTMCampaign)
			cryptoAdminRoute.DELETE("/utm/campaigns", controller.AdminClearUTMCampaigns)
		}

		payments := apiRouter.Group("/payments", middleware.DisableCache())
		{
			// The payment service verifies the provider's original query or body.
			payments.GET("/models/:id", middleware.TryUserAuth(), controller.GuestDonationAccess(), controller.GetModelDonationInfo)
			payments.POST("/crypto", middleware.TryUserAuth(), controller.GuestDonationAccess(), middleware.CriticalRateLimit(), controller.CreatePublicCryptoDonation)
			payments.POST("/crypto/submit", middleware.TryUserAuth(), controller.GuestDonationAccess(), middleware.CriticalRateLimit(), controller.SubmitCryptoTxHash)
			payments.GET("/crypto", middleware.TryUserAuth(), controller.GuestDonationAccess(), controller.GetPublicCryptoDonations)
			payments.GET("/providers", middleware.UserAuth(), controller.GetPaymentProviders)
			payments.POST("/orders", middleware.TryUserAuth(), controller.GuestDonationAccess(), middleware.CriticalRateLimit(), controller.CreatePaymentOrder)
			payments.GET("/orders/:id", middleware.TryUserAuth(), controller.GuestDonationAccess(), controller.GetPaymentOrder)
			payments.GET("/requests/:id", middleware.TryUserAuth(), controller.GuestDonationAccess(), controller.GetPaymentOrderByRequest)
			payments.GET("/models/:id/settings", middleware.AdminAuth(), middleware.RequirePermission(authz.ModelRead), controller.GetModelDonationSettings)
			payments.PUT("/models/:id/settings", middleware.AdminAuth(), middleware.RequirePermission(authz.ModelWrite), controller.SaveModelDonationSettings)
		}

		// Subscription billing (plans, purchase, admin management)
		subscriptionRoute := apiRouter.Group("/subscription")
		subscriptionRoute.Use(middleware.UserAuth())
		{
			subscriptionRoute.GET("/plans", controller.GetSubscriptionPlans)
			subscriptionRoute.GET("/self", controller.GetSubscriptionSelf)
			subscriptionRoute.PUT("/self/preference", controller.UpdateSubscriptionPreference)
			subscriptionRoute.PUT("/self/priority", controller.UpdateBillingPriority)
			subscriptionRoute.POST("/balance/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestBalancePay)
			subscriptionRoute.POST("/epay/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestEpay)
			subscriptionRoute.POST("/gateway/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestGateway)
			subscriptionRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestStripePay)
			subscriptionRoute.POST("/creem/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestCreemPay)
			subscriptionRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestWaffoPancakePay)
			subscriptionRoute.POST("/waffo/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestWaffo)
			subscriptionRoute.POST("/shopier/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestShopier)
			subscriptionRoute.POST("/paytr/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestPayTR)
			subscriptionRoute.POST("/paypal/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestPayPal)
			subscriptionRoute.POST("/iyzico/pay", middleware.CriticalRateLimit(), controller.SubscriptionRequestIyzico)
		}
		subscriptionAdminRoute := apiRouter.Group("/subscription/admin")
		subscriptionAdminRoute.Use(middleware.AdminAuth())
		{
			subscriptionAdminRoute.GET("/plans", middleware.RequirePermission(authz.SubscriptionRead), controller.AdminListSubscriptionPlans)
			subscriptionAdminRoute.POST("/plans", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminCreateSubscriptionPlan)
			subscriptionAdminRoute.PUT("/plans/:id", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminUpdateSubscriptionPlan)
			subscriptionAdminRoute.PATCH("/plans/:id", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminUpdateSubscriptionPlanStatus)
			subscriptionAdminRoute.DELETE("/plans/:id", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminDeleteSubscriptionPlan)
			subscriptionAdminRoute.POST("/bind", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminBindSubscription)
			subscriptionAdminRoute.POST("/plans/:id/subscriptions/reset", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminResetPlanSubscriptions)

			// User subscription management (admin)
			subscriptionAdminRoute.GET("/users/:id/subscriptions", middleware.RequirePermission(authz.SubscriptionRead), controller.AdminListUserSubscriptions)
			subscriptionAdminRoute.POST("/users/:id/subscriptions", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminCreateUserSubscription)
			subscriptionAdminRoute.POST("/users/:id/subscriptions/reset", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminResetUserSubscriptionsByPlan)
			subscriptionAdminRoute.POST("/user_subscriptions/:id/invalidate", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminInvalidateUserSubscription)
			subscriptionAdminRoute.DELETE("/user_subscriptions/:id", middleware.RequirePermission(authz.SubscriptionWrite), controller.AdminDeleteUserSubscription)
		}

		// Subscription payment callbacks (no auth)
		apiRouter.POST("/subscription/epay/notify", anonymousRequestBodyLimit, controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/notify", controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/return", controller.SubscriptionEpayReturn)
		apiRouter.POST("/subscription/epay/return", anonymousRequestBodyLimit, controller.SubscriptionEpayReturn)
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.AdminAuth())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.PUT("/", controller.UpdateOption)
			optionRoute.PUT("/bulk", controller.UpdateOptionsBulk)
			optionRoute.POST("/test-search-engine", middleware.RequirePermission(authz.SystemSettingWrite), controller.TestOnlineSearch)
			optionRoute.GET("/artificial-analysis/status", middleware.RequirePermission(authz.SystemSettingWrite), controller.GetArtificialAnalysisStatus)
			optionRoute.POST("/artificial-analysis/sync", middleware.RequirePermission(authz.SystemSettingWrite), controller.SyncArtificialAnalysis)
			optionRoute.POST("/payment_compliance", middleware.RootAuth(), controller.ConfirmPaymentCompliance)
			optionRoute.GET("/channel_affinity_cache", middleware.RootAuth(), controller.GetChannelAffinityCacheStats)
			optionRoute.DELETE("/channel_affinity_cache", middleware.RootAuth(), controller.ClearChannelAffinityCache)
			optionRoute.POST("/rest_model_ratio", middleware.RootAuth(), controller.ResetModelRatio)
			optionRoute.GET("/waffo-pancake/catalog", middleware.RootAuth(), controller.ListWaffoPancakeCatalog)
			optionRoute.POST("/waffo-pancake/pair", middleware.RootAuth(), controller.CreateWaffoPancakePair)
			optionRoute.POST("/waffo-pancake/save", middleware.RootAuth(), controller.SaveWaffoPancake)
			optionRoute.POST("/waffo-pancake/subscription-product", middleware.RootAuth(), controller.CreateWaffoPancakeSubscriptionProduct)
			optionRoute.GET("/waffo-pancake/subscription-product-options", middleware.RootAuth(), controller.ListWaffoPancakeSubscriptionProductOptions)
			optionRoute.POST("/test_email", middleware.AdminAuth(), controller.SendTestEmail)
			optionRoute.GET("/email_default_templates", middleware.AdminAuth(), controller.GetEmailDefaultTemplates)
			// The Auto Model card needs the default prompt and the ranking
			// dimensions, which live in the setting package.
			optionRoute.GET("/auto_model_meta", middleware.AdminAuth(), controller.GetAutoModelMeta)
			optionRoute.GET("/auto_model_stats", middleware.AdminAuth(), controller.GetAutoModelStats)
			optionRoute.GET("/discord-bot/guilds", middleware.RequirePermission(authz.SystemSettingRead), controller.GetDiscordBotGuilds)
			optionRoute.GET("/discord-bot/channels", middleware.RequirePermission(authz.SystemSettingRead), controller.GetDiscordBotChannels)
			optionRoute.GET("/discord-bot/roles", middleware.RequirePermission(authz.SystemSettingRead), controller.GetDiscordBotRoles)
		}

		// Managed Files (admin only, verify is also public)
		apiRouter.POST("/files/verify", controller.VerifyManagedFileAuth)
		apiRouter.POST("/files/verify-auth", controller.VerifyManagedFileAuth)
		managedFilesRoute := apiRouter.Group("/files")
		managedFilesRoute.Use(middleware.AdminAuth())
		{
			managedFilesRoute.GET("/", controller.ListManagedFiles)
			managedFilesRoute.POST("/upload", controller.UploadManagedFile)
			managedFilesRoute.POST("/download-url", controller.DownloadFileFromURL)
			managedFilesRoute.GET("/content", controller.GetManagedFileContent)
			managedFilesRoute.POST("/content", controller.SaveManagedFileContent)
			managedFilesRoute.POST("/settings", controller.UpdateManagedFileSettings)
			managedFilesRoute.DELETE("/", controller.DeleteManagedFile)
			managedFilesRoute.POST("/rename", controller.RenameManagedFile)
		}

		// Custom OAuth provider management (root only)
		customOAuthRoute := apiRouter.Group("/custom-oauth-provider")
		customOAuthRoute.Use(middleware.RootAuth())
		{
			customOAuthRoute.POST("/discovery", controller.FetchCustomOAuthDiscovery)
			customOAuthRoute.GET("/", controller.GetCustomOAuthProviders)
			customOAuthRoute.GET("/:id", controller.GetCustomOAuthProvider)
			customOAuthRoute.POST("/", controller.CreateCustomOAuthProvider)
			customOAuthRoute.PUT("/:id", controller.UpdateCustomOAuthProvider)
			customOAuthRoute.DELETE("/:id", controller.DeleteCustomOAuthProvider)
		}
		performanceRoute := apiRouter.Group("/performance")
		performanceRoute.Use(middleware.RootAuth())
		{
			performanceRoute.GET("/stats", controller.GetPerformanceStats)
			performanceRoute.DELETE("/disk_cache", controller.ClearDiskCache)
			performanceRoute.POST("/reset_stats", controller.ResetPerformanceStats)
			performanceRoute.POST("/gc", controller.ForceGC)
			performanceRoute.GET("/logs", controller.GetLogFiles)
			performanceRoute.DELETE("/logs", controller.CleanupLogFiles)
		}
		ratioSyncRoute := apiRouter.Group("/ratio_sync")
		ratioSyncRoute.Use(middleware.RootAuth())
		{
			ratioSyncRoute.GET("/channels", controller.GetSyncableChannels)
			ratioSyncRoute.POST("/fetch", controller.FetchUpstreamRatios)
		}
		registerChannelRoutes(apiRouter)
		registerAuthzRoutes(apiRouter)
		registerProxyPoolRoutes(apiRouter)
		registerScopedAPIRoutes(apiRouter)
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", middleware.SearchRateLimit(), controller.SearchTokens)
			tokenRoute.GET("/auto-groups", controller.GetTokenAutoGroups)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/:id/key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKey)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
			tokenRoute.POST("/batch", controller.DeleteTokenBatch)
			tokenRoute.POST("/batch/keys", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKeysBatch)
		}

		usageRoute := apiRouter.Group("/usage")
		usageRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			tokenUsageRoute := usageRoute.Group("/token")
			tokenUsageRoute.Use(middleware.TokenAuthReadOnly())
			{
				tokenUsageRoute.GET("/", controller.GetTokenUsage)
			}
		}

		redemptionRoute := apiRouter.Group("/redemption")
		redemptionRoute.Use(middleware.AdminAuth())
		{
			redemptionRoute.GET("/", middleware.RequirePermission(authz.RedemptionRead), controller.GetAllRedemptions)
			redemptionRoute.GET("/search", middleware.RequirePermission(authz.RedemptionRead), controller.SearchRedemptions)
			redemptionRoute.GET("/:id", middleware.RequirePermission(authz.RedemptionRead), controller.GetRedemption)
			redemptionRoute.POST("/", middleware.RequirePermission(authz.RedemptionWrite), controller.AddRedemption)
			redemptionRoute.PUT("/", middleware.RequirePermission(authz.RedemptionWrite), controller.UpdateRedemption)
			redemptionRoute.DELETE("/invalid", middleware.RequirePermission(authz.RedemptionWrite), controller.DeleteInvalidRedemption)
			redemptionRoute.DELETE("/:id", middleware.RequirePermission(authz.RedemptionWrite), controller.DeleteRedemption)
		}
		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.AdminAuth(), controller.GetAllLogs)
		logRoute.GET("/stat", middleware.AdminAuth(), controller.GetLogsStat)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/channel_affinity_usage_cache", middleware.AdminAuth(), controller.GetChannelAffinityUsageCacheStats)
		logRoute.GET("/search", middleware.AdminAuth(), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), middleware.SearchRateLimit(), controller.SearchUserLogs)
		// The export of the logs: the captcha of the download and the ten
		// minute cooldown are checked on the server, the file itself is built
		// by the panel from the rows this endpoint returns.
		logRoute.GET("/export", middleware.AdminAuth(), middleware.TurnstileCheck(), controller.GetLogsExport)
		logRoute.GET("/self/export", middleware.UserAuth(), middleware.TurnstileCheck(), controller.GetLogsSelfExport)
		logRoute.GET("/:id/payload", middleware.UserAuth(), controller.GetLogPayload)
		logRoute.GET("/:id/payload/media/:asset_id", middleware.UserAuth(), controller.GetLogPayloadMedia)
		logRoute.GET("/:id/payload/download", middleware.UserAuth(), controller.DownloadLogPayload)
		logRoute.GET("/payloads/stats", middleware.RootAuth(), controller.GetLogPayloadStats)
		logRoute.DELETE("/payloads", middleware.RootAuth(), controller.CleanupLogPayloads)

		systemTaskRoute := apiRouter.Group("/system-task")
		systemTaskRoute.Use(middleware.RootAuth())
		{
			systemTaskRoute.POST("/log-cleanup", controller.CreateLogCleanupSystemTask)
			systemTaskRoute.GET("/list", controller.ListSystemTasks)
			systemTaskRoute.GET("/current", controller.GetCurrentSystemTask)
			systemTaskRoute.GET("/:task_id", controller.GetSystemTask)
		}
		systemInfoRoute := apiRouter.Group("/system-info")
		systemInfoRoute.Use(middleware.RootAuth())
		{
			systemInfoRoute.GET("/instances", controller.ListSystemInstances)
			systemInfoRoute.DELETE("/stale-instances", controller.DeleteStaleSystemInstances)
			systemInfoRoute.DELETE("/instances/:node_name", controller.DeleteStaleSystemInstance)
		}

		dataRoute := apiRouter.Group("/data")
		dataRoute.GET("/", middleware.AdminAuth(), controller.GetAllQuotaDates)
		dataRoute.GET("/users", middleware.AdminAuth(), controller.GetQuotaDatesByUser)
		dataRoute.GET("/self", middleware.UserAuth(), controller.GetUserQuotaDates)
		dataRoute.GET("/flow", middleware.AdminAuth(), controller.GetAllFlowQuotaDates)
		dataRoute.GET("/flow/self", middleware.UserAuth(), controller.GetUserFlowQuotaDates)

		// The site wide statistics of the administration: the time series,
		// the distributions and the rankings of the whole installation.
		statisticsRoute := apiRouter.Group("/statistics")
		statisticsRoute.Use(middleware.AdminAuth(), middleware.RequirePermission(authz.StatisticsRead))
		{
			statisticsRoute.GET("/site", controller.GetSiteStatistics)
			statisticsRoute.GET("/donations", controller.GetDonationRanking)
			statisticsRoute.GET("/site/online-users", controller.GetActiveOnlineUsers)
			statisticsRoute.GET("/site/users", controller.SearchSiteStatsUsers)
			statisticsRoute.GET("/site/channels", controller.SearchSiteStatsChannels)
			statisticsRoute.GET("/site/groups", controller.GetGroups)
			statisticsRoute.GET("/clarity", controller.GetClarityInsights)
			statisticsRoute.GET("/google-analytics", controller.GetGoogleAnalyticsReport)
			statisticsRoute.GET("/google-search-console", controller.GetGoogleSearchConsoleReport)
			statisticsRoute.GET("/proxy-pool", controller.GetProxyPoolStatistics)
		}

		logRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			logRoute.GET("/token", middleware.TokenAuthReadOnly(), controller.GetLogByKey)
		}
		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.AdminAuth())
		{
			groupRoute.GET("/", controller.GetGroups)
		}

		prefillGroupRoute := apiRouter.Group("/prefill_group")
		prefillGroupRoute.Use(middleware.AdminAuth())
		{
			prefillGroupRoute.GET("/", controller.GetPrefillGroups)
			prefillGroupRoute.POST("/", controller.CreatePrefillGroup)
			prefillGroupRoute.PUT("/", controller.UpdatePrefillGroup)
			prefillGroupRoute.DELETE("/:id", controller.DeletePrefillGroup)
		}

		mjRoute := apiRouter.Group("/mj")
		mjRoute.GET("/self", middleware.UserAuth(), controller.GetUserMidjourney)
		mjRoute.GET("/", middleware.AdminAuth(), controller.GetAllMidjourney)

		// Playground and studio runtime configuration (media models, tool toggles, cloud chats, sandbox, uploads, downloads)
		playgroundConfigRoute := apiRouter.Group("/playground")
		{
			playgroundConfigRoute.GET("/sandbox-addresses", middleware.AdminAuth(), middleware.RequirePermission(authz.SystemSettingRead), controller.GetSandboxSourceAddresses)
			playgroundConfigRoute.GET("/config", middleware.UserAuth(), controller.GetPlaygroundConfig)
			playgroundConfigRoute.POST("/fetch-webpage", middleware.UserAuth(), controller.PlaygroundFetchWebpage)
			playgroundConfigRoute.GET("/chats", middleware.UserAuth(), controller.ListPlaygroundChats)
			playgroundConfigRoute.GET("/chats/:chat_uuid", middleware.UserAuth(), controller.GetPlaygroundChat)
			playgroundConfigRoute.POST("/chats", middleware.UserAuth(), controller.SavePlaygroundChat)
			playgroundConfigRoute.DELETE("/chats/:chat_uuid", middleware.UserAuth(), controller.DeletePlaygroundChat)
			playgroundConfigRoute.GET("/chats/:chat_uuid/artifact.zip", middleware.UserAuth(), controller.DownloadPlaygroundArtifactZip)
			playgroundConfigRoute.POST("/upload", middleware.UserAuth(), controller.UploadPlaygroundWorkspaceFile)
			playgroundConfigRoute.POST("/execute", middleware.UserAuth(), controller.ExecutePlaygroundCode)
			playgroundConfigRoute.POST("/artifacts/render", middleware.UserAuth(), controller.RenderPlaygroundArtifact)
			playgroundConfigRoute.POST("/downloads/create", middleware.UserAuth(), controller.CreatePlaygroundDownloadFile)
			playgroundConfigRoute.GET("/downloads/:file_uuid", middleware.UserAuth(), controller.DownloadPlaygroundFile)
		}
		apiRouter.GET("/public/artifacts/:share_id", controller.GetPublicPlaygroundArtifact)
		apiRouter.POST("/public/artifacts/:share_id/render", controller.RenderPublicPlaygroundArtifact)

		taskRoute := apiRouter.Group("/task")
		{
			taskRoute.GET("/self", middleware.UserAuth(), controller.GetUserTask)
			taskRoute.POST("/self/:task_id/cancel", middleware.UserAuth(), controller.CancelTask)
			taskRoute.GET("/", middleware.AdminAuth(), controller.GetAllTask)
		}

		// Ticket and Live Support routes
		apiRouter.POST("/public/ip-ban/appeal", controller.SubmitIPBanAppeal)

		ticketPublicRoute := apiRouter.Group("/ticket")
		{
			ticketPublicRoute.GET("/config", controller.GetTicketConfig)
			ticketPublicRoute.GET("/ws", controller.TicketWebSocket)
			ticketPublicRoute.GET("/media/:ticketId/:filename", controller.ServeTicketMedia)
			ticketPublicRoute.GET("", middleware.TryUserAuth(), controller.GetUserTickets)
			ticketPublicRoute.GET("/", middleware.TryUserAuth(), controller.GetUserTickets)
			ticketPublicRoute.POST("/guest", anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.CreateGuestTicket)
			ticketPublicRoute.GET("/guest/:sessionKey", controller.GetGuestTicket)
			ticketPublicRoute.POST("/guest/:sessionKey/message", controller.AddGuestTicketMessage)
			ticketPublicRoute.POST("/guest/:sessionKey/presence", anonymousRequestBodyLimit, controller.SetGuestTicketPresence)
			ticketPublicRoute.POST("/guest/:sessionKey/upload", controller.UploadGuestTicketMedia)
			ticketPublicRoute.POST("/guest/:sessionKey/connect-human", controller.ConnectHumanGuest)
			ticketPublicRoute.POST("/guest/:sessionKey/rate", controller.RateGuestTicket)
			ticketPublicRoute.GET("/guest/:sessionKey/transcript", controller.DownloadGuestTicketTranscript)
			ticketPublicRoute.POST("/:id/connect-human", middleware.TryUserAuth(), controller.ConnectHuman)
		}

		ticketRoute := apiRouter.Group("/ticket")
		ticketRoute.Use(middleware.UserAuth())
		{
			ticketRoute.POST("", middleware.TurnstileCheck(), controller.CreateTicket)
			ticketRoute.POST("/", middleware.TurnstileCheck(), controller.CreateTicket)
			ticketRoute.GET("/:id", controller.GetTicketDetail)
			ticketRoute.POST("/:id/message", controller.AddTicketMessage)
			ticketRoute.POST("/:id/presence", controller.SetTicketPresence)
			ticketRoute.POST("/:id/upload", controller.UploadTicketMedia)
			ticketRoute.PUT("/:id/close", controller.CloseTicket)
			ticketRoute.POST("/:id/rate", controller.RateTicket)
			ticketRoute.GET("/:id/transcript", controller.DownloadTicketTranscript)
			ticketRoute.POST("/:id/claim", controller.ClaimTicket)
		}

		adminTicketRoute := apiRouter.Group("/admin/ticket")
		adminTicketRoute.Use(middleware.AdminAuth())
		{
			adminTicketRoute.GET("", middleware.RequirePermission(authz.TicketRead), controller.AdminGetAllTickets)
			adminTicketRoute.GET("/", middleware.RequirePermission(authz.TicketRead), controller.AdminGetAllTickets)
			adminTicketRoute.GET("/:id/transcript", middleware.RequirePermission(authz.TicketRead), controller.DownloadTicketTranscript)
			adminTicketRoute.PUT("/:id", middleware.RequirePermission(authz.TicketWrite), controller.AdminUpdateTicket)
			adminTicketRoute.POST("/:id/message", middleware.RequirePermission(authz.TicketWrite), controller.AddTicketMessage)
			adminTicketRoute.POST("/:id/typing", middleware.RequirePermission(authz.TicketWrite), controller.SetTicketTyping)
			adminTicketRoute.DELETE("/:id", middleware.RequirePermission(authz.TicketDelete), controller.AdminDeleteTicket)
			adminTicketRoute.DELETE("/:id/permanent", middleware.RequirePermission(authz.TicketDelete), controller.AdminDeleteTicketPermanently)
			adminTicketRoute.POST("/bulk-delete", middleware.RequirePermission(authz.TicketDelete), controller.AdminBulkDeleteTickets)
			adminTicketRoute.POST("/bulk-status", middleware.RequirePermission(authz.TicketWrite), controller.AdminBulkUpdateTicketStatus)
		}

		adminTicketTemplatesRoute := apiRouter.Group("/admin/ticket-templates")
		adminTicketTemplatesRoute.Use(middleware.AdminAuth())
		{
			adminTicketTemplatesRoute.GET("", middleware.RequirePermission(authz.TicketRead), controller.ListMyTicketTemplates)
			adminTicketTemplatesRoute.GET("/", middleware.RequirePermission(authz.TicketRead), controller.ListMyTicketTemplates)
			adminTicketTemplatesRoute.POST("", middleware.RequirePermission(authz.TicketWrite), controller.CreateMyTicketTemplate)
			adminTicketTemplatesRoute.POST("/", middleware.RequirePermission(authz.TicketWrite), controller.CreateMyTicketTemplate)
			adminTicketTemplatesRoute.PUT("/:id", middleware.RequirePermission(authz.TicketWrite), controller.UpdateMyTicketTemplate)
			adminTicketTemplatesRoute.DELETE("/:id", middleware.RequirePermission(authz.TicketWrite), controller.DeleteMyTicketTemplate)
		}

		adminVideoRoute := apiRouter.Group("/admin/video")
		adminVideoRoute.Use(middleware.AdminAuth())
		{
			adminVideoRoute.POST("/watermark/logo", controller.UploadVideoWatermarkLogo)
			adminVideoRoute.POST("/watermark/render", controller.SaveVideoWatermarkRender)
			adminVideoRoute.GET("/list", controller.AdminListVideos)
			adminVideoRoute.POST("/delete", controller.AdminDeleteVideo)
		}

		vendorRoute := apiRouter.Group("/vendors")
		vendorRoute.Use(middleware.AdminAuth())
		{
			vendorRoute.GET("/", controller.GetAllVendors)
			vendorRoute.GET("/search", controller.SearchVendors)
			vendorRoute.GET("/:id", controller.GetVendorMeta)
			vendorRoute.POST("/", controller.CreateVendorMeta)
			vendorRoute.PUT("/", controller.UpdateVendorMeta)
			vendorRoute.DELETE("/:id", controller.DeleteVendorMeta)
			vendorRoute.POST("/upload", controller.UploadVendorLogo)
		}

		modelsRoute := apiRouter.Group("/models")
		modelsRoute.Use(middleware.AdminAuth())
		{
			modelsRoute.GET("/sync_upstream/preview", middleware.RequirePermission(authz.ModelRead), controller.SyncUpstreamPreview)
			modelsRoute.POST("/sync_upstream", middleware.RequirePermission(authz.ModelWrite), controller.SyncUpstreamModels)
			modelsRoute.GET("/missing", middleware.RequirePermission(authz.ModelRead), controller.GetMissingModels)
			modelsRoute.GET("/", middleware.RequirePermission(authz.ModelRead), controller.GetAllModelsMeta)
			modelsRoute.GET("/search", middleware.RequirePermission(authz.ModelRead), controller.SearchModelsMeta)
			modelsRoute.GET("/:id", middleware.RequirePermission(authz.ModelRead), controller.GetModelMeta)
			modelsRoute.POST("/", middleware.RequirePermission(authz.ModelWrite), controller.CreateModelMeta)
			modelsRoute.PUT("/", middleware.RequirePermission(authz.ModelWrite), controller.UpdateModelMeta)
			modelsRoute.DELETE("/:id", middleware.RequirePermission(authz.ModelWrite), controller.DeleteModelMeta)
		}

		// Reseller admin and self-service routes
		resellerRoute := apiRouter.Group("/reseller")
		resellerRoute.Use(middleware.ResellerAuth())
		{
			resellerRoute.GET("/summary", controller.ResellerGetSummary)
			resellerRoute.GET("/redemptions", controller.ResellerGetRedemptions)
			resellerRoute.POST("/redemptions", controller.ResellerCreateRedemption)
			resellerRoute.DELETE("/redemptions/:id", controller.ResellerDeleteRedemption)
		}

		// Public deployment callback (authenticated via per-deployment callback token)
		apiRouter.POST("/deployments/notebooks/:id/callback", controller.NotebookDeploymentCallback)
		apiRouter.POST("/deployments/fine_tuning/:job_id/callback", controller.FineTuningWorkerCallback)
		apiRouter.GET("/deployments/fine_tuning/:job_id/dataset", controller.FineTuningWorkerDownloadDataset)
		apiRouter.GET("/deployments/fine_tuning/:job_id/base_model", controller.FineTuningWorkerDownloadBaseModel)
		apiRouter.POST("/deployments/fine_tuning/:job_id/checkpoint", controller.FineTuningWorkerUploadCheckpoint)
		apiRouter.GET("/deployments/fine_tuning/:job_id/checkpoint", controller.FineTuningWorkerDownloadCheckpoint)
		apiRouter.POST("/deployments/fine_tuning/:job_id/upload_chunk", controller.FineTuningWorkerUploadChunk)
		apiRouter.POST("/deployments/fine_tuning/:job_id/artifact", controller.FineTuningWorkerUploadArtifact)
		apiRouter.GET("/deployments/fine_tuning/:job_id/artifact_download", controller.FineTuningWorkerDownloadArtifact)
		// Direct browser streaming download using short-lived signed ticket (zero Axios RAM buffering / Range resume)
		apiRouter.GET("/fine_tuning/download/:job_id", controller.DownloadFineTuningModelWithTicket)

		// Fine-tuning admin management & statistics
		fineTuningAdminRoute := apiRouter.Group("/fine_tuning/admin")
		fineTuningAdminRoute.Use(middleware.AdminAuth())
		{
			fineTuningAdminRoute.GET("/jobs", controller.AdminListFineTuningJobs)
			fineTuningAdminRoute.GET("/stats", controller.AdminGetFineTuningStats)
			fineTuningAdminRoute.DELETE("/jobs/:job_id", controller.AdminDeleteFineTuningJob)
		}

		// Deployments (model deployment management)
		deploymentsRoute := apiRouter.Group("/deployments")
		deploymentsRoute.Use(middleware.AdminAuth())
		{
			deploymentsRoute.GET("/settings", controller.GetModelDeploymentSettings)
			deploymentsRoute.GET("/accounts", controller.GetAllDeploymentAccounts)
			deploymentsRoute.PUT("/accounts/:provider", controller.UpdateProviderAccounts)
			deploymentsRoute.POST("/settings/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.POST("/huggingface/test-connection", controller.TestHuggingFaceConnection)
			deploymentsRoute.POST("/hostinger/test-connection", controller.TestHostingerConnection)
			deploymentsRoute.POST("/runpod/test-connection", controller.TestRunPodConnection)
			deploymentsRoute.POST("/colab/test-connection", controller.TestColabConnection)
			deploymentsRoute.POST("/colab/refresh-balance", controller.RefreshColabBalance)
			deploymentsRoute.POST("/colab/oauth/start", controller.StartColabOAuth)
			deploymentsRoute.POST("/colab/oauth/exchange", controller.ExchangeColabOAuth)
			deploymentsRoute.POST("/colab/oauth/disconnect", controller.DisconnectColabOAuth)
			deploymentsRoute.POST("/kaggle/test-connection", controller.TestKaggleConnection)
			deploymentsRoute.GET("/hf/search", controller.SearchHuggingFaceModels)
			deploymentsRoute.GET("/hf/files", controller.GetHuggingFaceModelFiles)
			deploymentsRoute.GET("/notebooks", controller.ListNotebookDeployments)
			deploymentsRoute.POST("/notebooks", controller.CreateNotebookDeployment)
			deploymentsRoute.POST("/notebooks/batch", controller.CreateNotebookDeploymentsBatch)
			deploymentsRoute.GET("/notebooks/:id", controller.GetNotebookDeployment)
			deploymentsRoute.GET("/notebooks/:id/logs", controller.GetNotebookDeploymentLogs)
			deploymentsRoute.PUT("/notebooks/:id", controller.UpdateNotebookDeployment)
			deploymentsRoute.DELETE("/notebooks/:id", controller.DeleteNotebookDeployment)
			deploymentsRoute.POST("/notebooks/:id/test", controller.TestNotebookDeployment)
			deploymentsRoute.POST("/notebooks/:id/test/start", controller.StartNotebookDeploymentTest)
			deploymentsRoute.GET("/notebooks/:id/test/status/:job_id", controller.GetNotebookDeploymentTestStatus)
			deploymentsRoute.GET("/huggingface/endpoints", controller.ListHfEndpoints)
			deploymentsRoute.POST("/huggingface/endpoints", controller.CreateHfEndpoint)
			deploymentsRoute.GET("/huggingface/endpoints/:name", controller.GetHfEndpoint)
			deploymentsRoute.POST("/huggingface/endpoints/:name/test", controller.TestHfEndpoint)
			deploymentsRoute.DELETE("/huggingface/endpoints/:name", controller.DeleteHfEndpoint)
			deploymentsRoute.GET("/", controller.GetAllDeployments)
			deploymentsRoute.GET("/search", controller.SearchDeployments)
			deploymentsRoute.POST("/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.GET("/hardware-types", controller.GetHardwareTypes)
			deploymentsRoute.GET("/locations", controller.GetLocations)
			deploymentsRoute.GET("/available-replicas", controller.GetAvailableReplicas)
			deploymentsRoute.POST("/price-estimation", controller.GetPriceEstimation)
			deploymentsRoute.GET("/check-name", controller.CheckClusterNameAvailability)
			deploymentsRoute.POST("/", controller.CreateDeployment)

			deploymentsRoute.GET("/:id", controller.GetDeployment)
			deploymentsRoute.GET("/:id/logs", controller.GetDeploymentLogs)
			deploymentsRoute.GET("/:id/containers", controller.ListDeploymentContainers)
			deploymentsRoute.GET("/:id/containers/:container_id", controller.GetContainerDetails)
			deploymentsRoute.PUT("/:id", controller.UpdateDeployment)
			deploymentsRoute.PUT("/:id/name", controller.UpdateDeploymentName)
			deploymentsRoute.POST("/:id/extend", controller.ExtendDeployment)
			deploymentsRoute.DELETE("/:id", controller.DeleteDeployment)
		}

		// BYOG Public & User Routes
		byogRoute := apiRouter.Group("/byog")
		{
			byogRoute.GET("/status", middleware.TryUserAuth(), controller.GetByogStatus)
			byogRoute.GET("/favicon.ico", controller.GetByogFaviconIcon)
			byogUserRoute := byogRoute.Group("/user")
			byogUserRoute.Use(middleware.UserAuth(), middleware.ByogEnabled())
			{
				byogUserRoute.GET("/nodes", controller.GetUserByogNodes)
				ownerClient := byogUserRoute.Group("/client")
				ownerClient.Use(func(c *gin.Context) { c.Set("byog_owner_access", true); c.Next() })
				ownerClient.GET("/status", controller.GetByogWorkerStatus)
				ownerClient.POST("/resources", controller.UpdateByogWorkerResources)
				ownerClient.POST("/test-inference", controller.TestByogNodeInference)
				byogUserRoute.GET("/pair/code", controller.GetUserPairingCode)
				byogUserRoute.PUT("/nodes/:id", controller.UpdateUserByogNode)
				byogUserRoute.DELETE("/nodes/:id", controller.DeleteUserByogNode)
				byogUserRoute.GET("/rewards", controller.GetUserRewardCatalog)
				byogUserRoute.POST("/rewards/:id/claim", controller.ClaimUserReward)
				byogUserRoute.POST("/appeal", controller.SubmitBanAppeal)
			}

			// BYOG Admin Routes
			byogAdminRoute := byogRoute.Group("/admin")
			byogAdminRoute.Use(middleware.AdminAuth())
			{
				byogAdminRoute.GET("/settings", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminSettings)
				byogAdminRoute.POST("/settings", middleware.RequirePermission(authz.ByogWrite), controller.UpdateByogAdminSettings)
				byogAdminRoute.GET("/rewards", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminRewards)
				byogAdminRoute.POST("/rewards", middleware.RequirePermission(authz.ByogWrite), controller.CreateByogAdminReward)
				byogAdminRoute.PUT("/rewards/:id", middleware.RequirePermission(authz.ByogWrite), controller.UpdateByogAdminReward)
				byogAdminRoute.DELETE("/rewards/:id", middleware.RequirePermission(authz.ByogWrite), controller.DeleteByogAdminReward)
				byogAdminRoute.GET("/claims", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminClaims)
				byogAdminRoute.POST("/claims/:id/approve", middleware.RequirePermission(authz.ByogWrite), controller.ApproveByogAdminClaim)
				byogAdminRoute.POST("/claims/:id/reject", middleware.RequirePermission(authz.ByogWrite), controller.RejectByogAdminClaim)
				byogAdminRoute.GET("/claims/export", middleware.RequirePermission(authz.ByogRead), controller.ExportByogAdminClaims)
				byogAdminRoute.GET("/rules", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminRules)
				byogAdminRoute.POST("/rules", middleware.RequirePermission(authz.ByogWrite), controller.CreateByogAdminRule)
				byogAdminRoute.PUT("/rules/:id", middleware.RequirePermission(authz.ByogWrite), controller.UpdateByogAdminRule)
				byogAdminRoute.DELETE("/rules/:id", middleware.RequirePermission(authz.ByogWrite), controller.DeleteByogAdminRule)
				byogAdminRoute.GET("/models", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminModels)
				byogAdminRoute.POST("/models", middleware.RequirePermission(authz.ByogWrite), controller.CreateByogAdminModel)
				byogAdminRoute.PUT("/models/:id", middleware.RequirePermission(authz.ByogWrite), controller.UpdateByogAdminModel)
				byogAdminRoute.DELETE("/models/:id", middleware.RequirePermission(authz.ByogWrite), controller.DeleteByogAdminModel)
				byogAdminRoute.GET("/hf/search", middleware.RequirePermission(authz.ByogRead), controller.SearchHuggingFaceModels)
				byogAdminRoute.GET("/hf/files", middleware.RequirePermission(authz.ByogRead), controller.GetHuggingFaceModelFiles)
				byogAdminRoute.POST("/models/:id/loras", middleware.RequirePermission(authz.ByogWrite), controller.CreateByogAdminLora)
				byogAdminRoute.DELETE("/loras/:id", middleware.RequirePermission(authz.ByogWrite), controller.DeleteByogAdminLora)
				byogAdminRoute.GET("/nodes", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminNodes)
				byogAdminRoute.GET("/nodes/:id/inspect", middleware.RequirePermission(authz.ByogRead), controller.InspectByogAdminNode)
				byogAdminRoute.DELETE("/nodes/:id", middleware.RequirePermission(authz.ByogWrite), controller.DeleteAdminByogNode)
				byogAdminRoute.GET("/banned", middleware.RequirePermission(authz.ByogRead), controller.GetByogAdminBannedNodes)
				byogAdminRoute.POST("/banned/:id/unban", middleware.RequirePermission(authz.ByogWrite), controller.UnbanByogAdminNode)
				// The observability of the network: the health summary, the
				// crash reports of the workers and the nodes that are stuck
				// with a failed model or a failed transfer.
				byogAdminRoute.GET("/observability/summary", middleware.RequirePermission(authz.ByogRead), controller.GetByogObservabilitySummary)
				byogAdminRoute.GET("/observability/crash-reports", middleware.RequirePermission(authz.ByogRead), controller.GetByogCrashReports)
				byogAdminRoute.DELETE("/observability/crash-reports", middleware.RequirePermission(authz.ByogWrite), controller.ClearByogCrashReports)
				byogAdminRoute.GET("/observability/download-errors", middleware.RequirePermission(authz.ByogRead), controller.GetByogDownloadErrors)
			}
		}

		// BYOG Worker endpoints under /api/v1/worker and /api/byog/worker
		workerRoute := apiRouter.Group("/v1/worker")
		{
			workerRoute.POST("/register", controller.RegisterByogWorker)
			workerRoute.GET("/tunnel", controller.ByogWorkerTunnel)
			workerRoute.POST("/telemetry/crash", controller.ReportByogWorkerCrash)
			workerRoute.GET("/version", middleware.ByogEnabled(), controller.GetByogWorkerVersion)
			workerRoute.GET("/download/:platform/:arch", middleware.ByogEnabled(), controller.DownloadByogWorker)
			workerRoute.GET("/models/:model_id/file", controller.ServeByogWorkerModel)
			workerRoute.HEAD("/models/:model_id/file", controller.ServeByogWorkerModel)
			workerRoute.POST("/test-inference", controller.TestByogNodeInference)
			workerRoute.GET("/bootstrap", controller.GetByogBootstrap)
			workerRoute.GET("/setup/policies", controller.GetByogSetupPolicies)
			workerRoute.GET("/status", controller.GetByogWorkerStatus)
			workerRoute.POST("/resources", controller.UpdateByogWorkerResources)
			// The client measures the latency and the bandwidth of its network
			// against the installation, the panel shows the measured values.
			workerRoute.GET("/ping", controller.PingByogWorker)
			workerRoute.GET("/bandwidth", controller.MeasureByogWorkerBandwidth)
			workerRoute.POST("/bandwidth", controller.MeasureByogWorkerBandwidth)
		}
		byogWorkerAlias := apiRouter.Group("/byog/worker")
		{
			byogWorkerAlias.POST("/register", controller.RegisterByogWorker)
			byogWorkerAlias.GET("/tunnel", controller.ByogWorkerTunnel)
			byogWorkerAlias.GET("/download/:platform/:arch", middleware.ByogEnabled(), controller.DownloadByogWorker)
			byogWorkerAlias.GET("/models/:model_id/file", controller.ServeByogWorkerModel)
			byogWorkerAlias.HEAD("/models/:model_id/file", controller.ServeByogWorkerModel)
			byogWorkerAlias.POST("/test-inference", controller.TestByogNodeInference)
			byogWorkerAlias.GET("/status", controller.GetByogWorkerStatus)
			byogWorkerAlias.POST("/resources", controller.UpdateByogWorkerResources)
			byogWorkerAlias.GET("/ping", controller.PingByogWorker)
			byogWorkerAlias.GET("/bandwidth", controller.MeasureByogWorkerBandwidth)
			byogWorkerAlias.POST("/bandwidth", controller.MeasureByogWorkerBandwidth)
		}
	}
}
