/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
export const sandboxUnitBytes = {
  kbps: 1000 / 8,
  Mbps: 1_000_000 / 8,
  Gbps: 1_000_000_000 / 8,
  'kB/s': 1000,
  'MB/s': 1_000_000,
  'GB/s': 1_000_000_000,
  'KiB/s': 1024,
  'MiB/s': 1024 ** 2,
  'GiB/s': 1024 ** 3,
} as const

export type SandboxBandwidthUnit = keyof typeof sandboxUnitBytes

export type SystemOption = {
  key: string
  value: string
}

export type SystemOptionKey = string

export type SystemOptionsResponse = {
  success: boolean
  message: string
  data: SystemOption[]
}

export type UpdateOptionRequest = {
  key: string
  value: string | boolean | number
}

export type UpdateOptionsBulkRequest = {
  options: Record<string, string | boolean | number>
}

export type UpdateOptionResponse = {
  success: boolean
  message: string
  code?: string
}

export type ConfirmPaymentComplianceResponse = {
  success: boolean
  message: string
  data?: {
    confirmed: boolean
    terms_version: string
    confirmed_at: number
    confirmed_by: number
  }
}

export type SystemTaskStatus = 'pending' | 'running' | 'succeeded' | 'failed'

export type SystemTask<
  TPayload = Record<string, unknown>,
  TState = Record<string, unknown>,
  TResult = Record<string, unknown>,
> = {
  id: number
  task_id: string
  type: string
  status: SystemTaskStatus
  active_key?: string
  payload?: TPayload
  state?: TState
  result?: TResult
  error?: string
  locked_by?: string
  locked_until?: number
  created_at: number
  updated_at: number
}

export type LogCleanupTaskPayload = {
  target_timestamp: number
  batch_size: number
}

export type LogCleanupTaskState = {
  total: number
  processed: number
  progress: number
  remaining: number
}

export type LogCleanupTaskResult = {
  deleted_count: number
}

export type LogCleanupTask = SystemTask<
  LogCleanupTaskPayload,
  LogCleanupTaskState,
  LogCleanupTaskResult
>

export type SystemTaskResponse<TTask = SystemTask | null> = {
  success: boolean
  message: string
  data?: TTask
}

export type SystemTaskListResponse = {
  success: boolean
  message: string
  data?: SystemTask[]
}

export type SiteSettings = {
  Notice: string
  NoticeTranslations?: string
  SystemName: string
  Logo: string
  LogoDark: string
  Favicon: string
  HideHeaderSiteName: boolean
  HeaderLogoHeight: number
  Footer: string
  About: string
  HomePageContent: string
  ServerAddress: string
  DocsLink?: string
  'legal.user_agreement': string
  'legal.privacy_policy': string
  HeaderNavModules: string
  SidebarModulesAdmin: string
  SidebarModuleTags: string
  SidebarModuleTagColor: string
  CustomNavItems: string
  SEOTitlePrefix: string
  SEODescription: string
  SEOKeywords: string
  SEOSocialImage: string
  RobotsPolicy: 'allow_all' | 'block_all' | 'block_ai' | 'custom'
  RobotsCustomRules: string
  SitemapCustomUrls: string
  LLMSTxt: string
  LLMSFullTxt: string
  BlogEnabled: boolean
  AdSenseClientId: string
  AdSenseSlotId: string
  AdsEnabled: boolean
  /** System-wide maintenance toggle (stored as maintenance_mode.enabled). */
  MaintenanceModeEnabled: string
  MaintenanceModeETA: string
  MaintenanceModeMessage: string
  AdsMode: 'adsense' | 'custom' | 'both'
  /** Surfaces that may carry ads, comma separated (`blog`, `console`). */
  AdsSurfaces: string
  /** Comma-separated list of user groups that never see ads. */
  AdsExemptGroups?: string
  AdsExemptUsers?: string
  CustomAds: string
  GoogleAnalyticsId?: string
  UmamiWebsiteId?: string
  UmamiScriptUrl?: string
  ClarityProjectId?: string

  // Multilingual SEO (8 Languages: tr, en, zh_CN, zh_TW, fr, ru, ja, vi)
  SEOTitlePrefix_tr?: string
  SEOTitlePrefix_en?: string
  SEOTitlePrefix_zh_CN?: string
  SEOTitlePrefix_zh_TW?: string
  SEOTitlePrefix_fr?: string
  SEOTitlePrefix_ru?: string
  SEOTitlePrefix_ja?: string
  SEOTitlePrefix_vi?: string

  SEODescription_tr?: string
  SEODescription_en?: string
  SEODescription_zh_CN?: string
  SEODescription_zh_TW?: string
  SEODescription_fr?: string
  SEODescription_ru?: string
  SEODescription_ja?: string
  SEODescription_vi?: string

  SEOKeywords_tr?: string
  SEOKeywords_en?: string
  SEOKeywords_zh_CN?: string
  SEOKeywords_zh_TW?: string
  SEOKeywords_fr?: string
  SEOKeywords_ru?: string
  SEOKeywords_ja?: string
  SEOKeywords_vi?: string

  PrivacyPolicy_tr?: string
  PrivacyPolicy_en?: string
  PrivacyPolicy_zh_CN?: string
  PrivacyPolicy_zh_TW?: string
  PrivacyPolicy_fr?: string
  PrivacyPolicy_ru?: string
  PrivacyPolicy_ja?: string
  PrivacyPolicy_vi?: string

  TermsOfService_tr?: string
  TermsOfService_en?: string
  TermsOfService_zh_CN?: string
  TermsOfService_zh_TW?: string
  TermsOfService_fr?: string
  TermsOfService_ru?: string
  TermsOfService_ja?: string
  TermsOfService_vi?: string

  // Multilingual System Info (8 Languages: tr, en, zh_CN, zh_TW, fr, ru, ja, vi)
  SystemName_tr?: string
  SystemName_en?: string
  SystemName_zh_CN?: string
  SystemName_zh_TW?: string
  SystemName_fr?: string
  SystemName_ru?: string
  SystemName_ja?: string
  SystemName_vi?: string

  Footer_tr?: string
  Footer_en?: string
  Footer_zh_CN?: string
  Footer_zh_TW?: string
  Footer_fr?: string
  Footer_ru?: string
  Footer_ja?: string
  Footer_vi?: string

  About_tr?: string
  About_en?: string
  About_zh_CN?: string
  About_zh_TW?: string
  About_fr?: string
  About_ru?: string
  About_ja?: string
  About_vi?: string

  HomePageContent_tr?: string
  HomePageContent_en?: string
  HomePageContent_zh_CN?: string
  HomePageContent_zh_TW?: string
  HomePageContent_fr?: string
  HomePageContent_ru?: string
  HomePageContent_ja?: string
  HomePageContent_vi?: string

  'legal.user_agreement_tr'?: string
  'legal.user_agreement_en'?: string
  'legal.user_agreement_zh_CN'?: string
  'legal.user_agreement_zh_TW'?: string
  'legal.user_agreement_fr'?: string
  'legal.user_agreement_ru'?: string
  'legal.user_agreement_ja'?: string
  'legal.user_agreement_vi'?: string

  'legal.privacy_policy_tr'?: string
  'legal.privacy_policy_en'?: string
  'legal.privacy_policy_zh_CN'?: string
  'legal.privacy_policy_zh_TW'?: string
  'legal.privacy_policy_fr'?: string
  'legal.privacy_policy_ru'?: string
  'legal.privacy_policy_ja'?: string
  'legal.privacy_policy_vi'?: string

  DocsLink_tr?: string
  DocsLink_en?: string
  DocsLink_zh_CN?: string
  DocsLink_zh_TW?: string
  DocsLink_fr?: string
  DocsLink_ru?: string
  DocsLink_ja?: string
  DocsLink_vi?: string
}

export type AuthSettings = {
  PasswordLoginEnabled: boolean
  PasswordRegisterEnabled: boolean
  EmailVerificationEnabled: boolean
  RegisterEnabled: boolean
  EmailDomainRestrictionEnabled: boolean
  EmailAliasRestrictionEnabled: boolean
  EmailGmailVerifierEnabled: boolean
  EmailDomainWhitelist: string
  ServerAddress: string
  GitHubOAuthEnabled: boolean
  GitHubClientId: string
  GitHubClientSecret: string
  'discord.enabled': boolean
  'discord.client_id': string
  'discord.client_secret': string
  'oidc.enabled': boolean
  'oidc.display_name': string
  'oidc.client_id': string
  'oidc.client_secret': string
  'oidc.well_known': string
  'oidc.authorization_endpoint': string
  'oidc.token_endpoint': string
  'oidc.user_info_endpoint': string
  TelegramOAuthEnabled: boolean
  TelegramBotToken: string
  TelegramBotName: string
  LinuxDOOAuthEnabled: boolean
  LinuxDOClientId: string
  LinuxDOClientSecret: string
  LinuxDOMinimumTrustLevel: string
  WeChatAuthEnabled: boolean
  WeChatServerAddress: string
  WeChatServerToken: string
  WeChatAccountQRCodeImageURL: string
  TurnstileCheckEnabled: boolean
  TurnstileSiteKey: string
  TurnstileSecretKey: string
  CaptchaType: 'off' | 'turnstile' | 'recaptcha' | 'hcaptcha' | 'image'
  CaptchaFallbackEnabled: boolean
  CaptchaProviderOrder?: string
  RecaptchaSiteKey: string
  RecaptchaSecretKey: string
  HCaptchaSiteKey: string
  HCaptchaSecretKey: string
  MTCaptchaSiteKey: string
  MTCaptchaPrivateKey: string
  AltchaHMACKey: string
  'passkey.enabled': boolean
  'passkey.rp_display_name': string
  'passkey.rp_id': string
  'passkey.origins': string
  'passkey.allow_insecure_origin': boolean
  'passkey.user_verification': 'required' | 'preferred' | 'discouraged'
  'passkey.attachment_preference': '' | 'platform' | 'cross-platform'
  'public_auth_setting.mail_global_hourly_enabled'?: boolean
  'public_auth_setting.mail_global_hourly_limit'?: number
  'public_auth_setting.mail_ip_daily_enabled'?: boolean
  'public_auth_setting.mail_ip_daily_limit'?: number
  'public_auth_setting.register_global_hourly_enabled'?: boolean
  'public_auth_setting.register_global_hourly_limit'?: number
  'public_auth_setting.register_ip_daily_enabled'?: boolean
  'public_auth_setting.register_ip_daily_limit'?: number
  'public_auth_setting.recipient_cooldown_enabled'?: boolean
  'public_auth_setting.recipient_cooldown_seconds'?: number
  'public_auth_setting.recipient_daily_enabled'?: boolean
  'public_auth_setting.recipient_daily_limit'?: number
  'public_auth_setting.email_verification_rate_enabled'?: boolean
  'public_auth_setting.email_verification_rate_max'?: number
  'public_auth_setting.email_verification_rate_window_seconds'?: number
  'public_auth_setting.email_verification_daily_enabled'?: boolean
  'public_auth_setting.email_verification_daily_max'?: number
}

export type ContentSettings = {
  'console_setting.api_info': string
  'console_setting.announcements': string
  'console_setting.faq': string
  'console_setting.uptime_kuma_groups': string
  'console_setting.api_info_enabled': boolean
  'console_setting.announcements_enabled': boolean
  'console_setting.faq_enabled': boolean
  'console_setting.uptime_kuma_enabled': boolean
  'console_setting.group_rate_limit_box_enabled': boolean
  'console_setting.model_tags_box_enabled': boolean
  'console_setting.model_tags_config': string
  'console_setting.pricing_page_config': string
  DataExportEnabled: boolean
  DataExportDefaultTime: string
  DataExportInterval: number
  Chats: string
  DrawingEnabled: boolean
  MjNotifyEnabled: boolean
  MjAccountFilterEnabled: boolean
  MjForwardUrlEnabled: boolean
  MjModeClearEnabled: boolean
  MjActionCheckSuccessEnabled: boolean
  AnnouncementBars?: string
}

export type ModelSettings = {
  'global.pass_through_request_enabled': boolean
  'global.thinking_model_blacklist': string
  'global.chat_completions_to_responses_policy': string
  'general_setting.ping_interval_enabled': boolean
  'general_setting.ping_interval_seconds': number
  'gemini.safety_settings': string
  'gemini.version_settings': string
  'gemini.supported_imagine_models': string
  'gemini.thinking_adapter_enabled': boolean
  'gemini.thinking_adapter_budget_tokens_percentage': number
  'gemini.function_call_thought_signature_enabled': boolean
  'gemini.remove_function_response_id_enabled': boolean
  'claude.model_headers_settings': string
  'claude.default_max_tokens': string
  'claude.thinking_adapter_enabled': boolean
  'claude.thinking_adapter_budget_tokens_percentage': number
  'grok.violation_deduction_enabled': boolean
  'grok.violation_deduction_amount': number
  ModelPrice: string
  ModelRatio: string
  CacheRatio: string
  CreateCacheRatio: string
  CompletionRatio: string
  ImageRatio: string
  AudioRatio: string
  AudioCompletionRatio: string
  ExposeRatioEnabled: boolean
  'billing_setting.billing_mode': string
  'billing_setting.billing_expr': string
  'tool_price_setting.prices': string
  TopupGroupRatio: string
  GroupRatio: string
  UserUsableGroups: string
  GroupGroupRatio: string
  AutoGroups: string
  MaxTokenAutoGroups: number
  DefaultUseAutoGroup: boolean
  'group_ratio_setting.group_special_usable_group': string
  RetryTimes: number
  ChannelDisableThreshold: string
  AutomaticDisableChannelEnabled: boolean
  AutomaticEnableChannelEnabled: boolean
  AutomaticDisableKeywords: string
  AutomaticDisableStatusCodes: string
  AutomaticRetryStatusCodes: string
  'monitor_setting.auto_test_channel_enabled': boolean
  'monitor_setting.auto_test_channel_minutes': number
  'monitor_setting.channel_test_concurrency': number
  'monitor_setting.channel_test_mode':
    | 'scheduled_all'
    | 'auto_ban_only'
    | 'passive_recovery'
  'channel_affinity_setting.enabled': boolean
  'channel_affinity_setting.switch_on_success': boolean
  'channel_affinity_setting.keep_on_channel_disabled': boolean
  'channel_affinity_setting.max_entries': number
  'channel_affinity_setting.default_ttl_seconds': number
  'channel_affinity_setting.rules': string
  'model_deployment.priority'?: string
  'model_deployment.fine_tuning.enabled'?: boolean | string
  'model_deployment.fine_tuning.price_per_second'?: number | string
  'model_deployment.fine_tuning.gpu_multipliers'?: string
  'model_deployment.fine_tuning.colab_normal_ram_multiplier'?: number | string
  'model_deployment.fine_tuning.colab_high_ram_multiplier'?: number | string
  'model_deployment.fine_tuning.retention_days'?: number | string
  'model_deployment.fine_tuning.expiry_warning_days'?: number | string
  'model_deployment.fine_tuning.max_storage_gb'?: number | string
  'model_deployment.fine_tuning.serving_enabled'?: boolean | string
  'model_deployment.fine_tuning.serving_gpu_multipliers'?: string
  'model_deployment.fine_tuning.serving_colab_normal_ram_multiplier'?:
    | number
    | string
  'model_deployment.fine_tuning.serving_colab_high_ram_multiplier'?:
    | number
    | string
  'model_deployment.ionet.api_key': string
  'model_deployment.ionet.enabled': boolean
  'model_deployment.ionet.idle_timeout_seconds'?: number
  'model_deployment.modal.enabled'?: boolean
  'model_deployment.modal.token_id'?: string
  'model_deployment.modal.token_secret'?: string
  'model_deployment.modal.shared_volume_path'?: string
  'model_deployment.modal.idle_timeout_seconds'?: number
  'model_deployment.huggingface.enabled'?: boolean
  'model_deployment.huggingface.token'?: string
  'model_deployment.huggingface.org'?: string
  'model_deployment.huggingface.idle_timeout_seconds'?: number
  'model_deployment.hostinger.enabled'?: boolean
  'model_deployment.hostinger.api_key'?: string
  'model_deployment.hostinger.idle_timeout_seconds'?: number
  'model_deployment.runpod.enabled'?: boolean
  'model_deployment.runpod.api_key'?: string
  'model_deployment.runpod.idle_timeout_seconds'?: number
  'model_deployment.colab.enabled'?: boolean
  'model_deployment.colab.access_token'?: string
  'model_deployment.colab.refresh_token'?: string
  'model_deployment.colab.account_email'?: string
  'model_deployment.colab.project_id'?: string
  'model_deployment.colab.region'?: string
  'model_deployment.colab.idle_timeout_seconds'?: number
  'model_deployment.kaggle.enabled'?: boolean
  'model_deployment.kaggle.username'?: string
  'model_deployment.kaggle.api_key'?: string
  'model_deployment.kaggle.idle_timeout_seconds'?: number
}

export type BillingSettings = {
  QuotaForNewUser: number
  PreConsumedQuota: number
  TopUpLink: string
  'referral_setting.enabled': boolean
  'referral_setting.invitee_real': number
  'referral_setting.invitee_display': number
  'referral_setting.inviter_real': number
  'referral_setting.inviter_display': number
  'referral_setting.excluded_channel_ids': number[]
  'general_setting.docs_link': string
  DocsLink_tr: string
  DocsLink_en: string
  DocsLink_zh_CN: string
  DocsLink_zh_TW: string
  DocsLink_fr: string
  DocsLink_ru: string
  DocsLink_ja: string
  DocsLink_vi: string
  'quota_setting.enable_free_model_pre_consume': boolean
  'quota_setting.always_cache_hit': boolean
  QuotaPerUnit: number
  USDExchangeRate: number
  'general_setting.quota_display_type': string
  'general_setting.custom_currency_symbol': string
  'general_setting.custom_currency_exchange_rate': number
  'general_setting.display_currencies': string
  'general_setting.auto_exchange_rates': boolean
  DisplayInCurrencyEnabled: boolean
  DisplayTokenStatEnabled: boolean
  ModelPrice: string
  ModelRatio: string
  CacheRatio: string
  CreateCacheRatio: string
  CompletionRatio: string
  ImageRatio: string
  AudioRatio: string
  AudioCompletionRatio: string
  ExposeRatioEnabled: boolean
  'billing_setting.billing_mode': string
  'billing_setting.billing_expr': string
  'tool_price_setting.prices': string
  TopupGroupRatio: string
  GroupRatio: string
  UserUsableGroups: string
  GroupGroupRatio: string
  AutoGroups: string
  MaxTokenAutoGroups: number
  DefaultUseAutoGroup: boolean
  'group_ratio_setting.group_special_usable_group': string
  PayAddress: string
  EpayId: string
  EpayKey: string
  Price: number
  MinTopUp: number
  CustomCallbackAddress: string
  PayMethods: string
  'payment_setting.amount_options': string
  'payment_setting.amount_discount': string
  'payment_setting.compliance_confirmed': boolean
  'payment_setting.compliance_terms_version': string
  'payment_setting.compliance_confirmed_at': number
  'payment_setting.compliance_confirmed_by': number
  'payment_setting.compliance_confirmed_ip': string
  StripeApiSecret: string
  StripeWebhookSecret: string
  StripePriceId: string
  StripeUnitPrice: number
  StripeMinTopUp: number
  StripePromotionCodesEnabled: boolean
  CreemApiKey: string
  CreemWebhookSecret: string
  CreemTestMode: boolean
  CreemProducts: string
  WaffoEnabled: boolean
  WaffoApiKey: string
  WaffoPrivateKey: string
  WaffoPublicCert: string
  WaffoSandboxPublicCert: string
  WaffoSandboxApiKey: string
  WaffoSandboxPrivateKey: string
  WaffoSandbox: boolean
  WaffoMerchantId: string
  WaffoCurrency: string
  WaffoUnitPrice: number
  WaffoMinTopUp: number
  WaffoNotifyUrl: string
  WaffoReturnUrl: string
  WaffoPayMethods: string
  WaffoPancakeMerchantID: string
  WaffoPancakePrivateKey: string
  WaffoPancakeReturnURL: string
  // Bound by the operator through the catalog flow in the admin Pancake
  // section (saved via /api/option/waffo-pancake/save).
  WaffoPancakeStoreID: string
  WaffoPancakeProductID: string
  EnableBillingRequests: boolean
  EnableBillingTokens: boolean
  EnableBillingSubscription: boolean
  EnableBillingWallet: boolean
  BillingPoolModelFilterModeRequests?: string
  BillingPoolModelsRequests?: string
  BillingPoolModelFilterModeTokens?: string
  BillingPoolModelsTokens?: string
  BillingPoolModelFilterModeSubscription?: string
  BillingPoolModelsSubscription?: string
  BillingPoolModelFilterModeWallet?: string
  BillingPoolModelsWallet?: string
  EpayProviders?: string
  ShopierApiKey: string
  ShopierApiSecret: string
  ShopierWebsiteIndex: string
  PayTRMerchantId: string
  PayTRMerchantKey: string
  PayTRMerchantSalt: string
  PayTRTestMode: boolean
  PayPalClientId: string
  PayPalClientSecret: string
  PayPalMode: string
  IyzicoApiKey: string
  IyzicoSecretKey: string
  IyzicoBaseUrl: string
  ShopifyStoreDomain: string
  ShopifyAccessToken: string
  ShopifyWebhookSecret: string
  EnableDirectLinkTopup?: boolean
  DirectLinkUrl?: string
  DirectLinkTitle?: string
  DirectLinkDescription?: string
  DirectLinkMinTopup?: number
  DirectLinkProviders?: string
  EnableCryptoTopup?: boolean
  CryptoWallets?: string
  CryptoInstructions?: string
  CryptoMinTopup?: number
  'checkin_setting.enabled': boolean
  'checkin_setting.min_quota': number
  'checkin_setting.max_quota': number
}

export type OperationsSettings = {
  ProxyPoolEnabled?: boolean
  ProxyAutoTestIntervalMinutes?: string | number
  ProxyAutoDisableUnhealthy?: boolean
  ProxySourceRefreshEnabled?: boolean
  DefaultCollapseSidebar: boolean
  DemoSiteEnabled: boolean
  SelfUseModeEnabled: boolean
  /** Whether GET /v1/models needs an API key. On by default. */
  ModelsAPIRequireKey: boolean
  QuotaRemindThreshold: string
  SMTPServer: string
  SMTPPort: string
  SMTPAccount: string
  SMTPFrom: string
  SMTPToken: string
  SMTPSSLEnabled: boolean
  SMTPStartTLSEnabled: boolean
  SMTPInsecureSkipVerify: boolean
  SMTPForceAuthLogin: boolean
  /** Selector of the DKIM key of the domain, empty when the provider uses a
   * common one. The mail health panel asks the DNS for this name as well. */
  DKIMSelector: string
  // Email verification (8 languages: tr, en, zh_CN, zh_TW, fr, ru, ja, vi)
  EmailSubject_verification_tr?: string
  EmailBody_verification_tr?: string
  EmailSubject_verification_en?: string
  EmailBody_verification_en?: string
  EmailSubject_verification_zh_CN?: string
  EmailBody_verification_zh_CN?: string
  EmailSubject_verification_zh_TW?: string
  EmailBody_verification_zh_TW?: string
  EmailSubject_verification_fr?: string
  EmailBody_verification_fr?: string
  EmailSubject_verification_ru?: string
  EmailBody_verification_ru?: string
  EmailSubject_verification_ja?: string
  EmailBody_verification_ja?: string
  EmailSubject_verification_vi?: string
  EmailBody_verification_vi?: string

  // Password reset (8 languages: tr, en, zh_CN, zh_TW, fr, ru, ja, vi)
  EmailSubject_password_reset_tr?: string
  EmailBody_password_reset_tr?: string
  EmailSubject_password_reset_en?: string
  EmailBody_password_reset_en?: string
  EmailSubject_password_reset_zh_CN?: string
  EmailBody_password_reset_zh_CN?: string
  EmailSubject_password_reset_zh_TW?: string
  EmailBody_password_reset_zh_TW?: string
  EmailSubject_password_reset_fr?: string
  EmailBody_password_reset_fr?: string
  EmailSubject_password_reset_ru?: string
  EmailBody_password_reset_ru?: string
  EmailSubject_password_reset_ja?: string
  EmailBody_password_reset_ja?: string
  EmailSubject_password_reset_vi?: string
  EmailBody_password_reset_vi?: string

  // system_error
  EmailSubject_system_error_tr?: string
  EmailBody_system_error_tr?: string
  EmailSubject_system_error_en?: string
  EmailBody_system_error_en?: string
  EmailSubject_system_error_zh_CN?: string
  EmailBody_system_error_zh_CN?: string
  EmailSubject_system_error_zh_TW?: string
  EmailBody_system_error_zh_TW?: string
  EmailSubject_system_error_fr?: string
  EmailBody_system_error_fr?: string
  EmailSubject_system_error_ru?: string
  EmailBody_system_error_ru?: string
  EmailSubject_system_error_ja?: string
  EmailBody_system_error_ja?: string
  EmailSubject_system_error_vi?: string
  EmailBody_system_error_vi?: string

  // quota_warning
  EmailSubject_quota_warning_tr?: string
  EmailBody_quota_warning_tr?: string
  EmailSubject_quota_warning_en?: string
  EmailBody_quota_warning_en?: string
  EmailSubject_quota_warning_zh_CN?: string
  EmailBody_quota_warning_zh_CN?: string
  EmailSubject_quota_warning_zh_TW?: string
  EmailBody_quota_warning_zh_TW?: string
  EmailSubject_quota_warning_fr?: string
  EmailBody_quota_warning_fr?: string
  EmailSubject_quota_warning_ru?: string
  EmailBody_quota_warning_ru?: string
  EmailSubject_quota_warning_ja?: string
  EmailBody_quota_warning_ja?: string
  EmailSubject_quota_warning_vi?: string
  EmailBody_quota_warning_vi?: string

  // ticket_created
  EmailSubject_ticket_created_tr?: string
  EmailBody_ticket_created_tr?: string
  EmailSubject_ticket_created_en?: string
  EmailBody_ticket_created_en?: string
  EmailSubject_ticket_created_zh_CN?: string
  EmailBody_ticket_created_zh_CN?: string
  EmailSubject_ticket_created_zh_TW?: string
  EmailBody_ticket_created_zh_TW?: string
  EmailSubject_ticket_created_fr?: string
  EmailBody_ticket_created_fr?: string
  EmailSubject_ticket_created_ru?: string
  EmailBody_ticket_created_ru?: string
  EmailSubject_ticket_created_ja?: string
  EmailBody_ticket_created_ja?: string
  EmailSubject_ticket_created_vi?: string
  EmailBody_ticket_created_vi?: string

  // ticket_replied
  EmailSubject_ticket_replied_tr?: string
  EmailBody_ticket_replied_tr?: string
  EmailSubject_ticket_replied_en?: string
  EmailBody_ticket_replied_en?: string
  EmailSubject_ticket_replied_zh_CN?: string
  EmailBody_ticket_replied_zh_CN?: string
  EmailSubject_ticket_replied_zh_TW?: string
  EmailBody_ticket_replied_zh_TW?: string
  EmailSubject_ticket_replied_fr?: string
  EmailBody_ticket_replied_fr?: string
  EmailSubject_ticket_replied_ru?: string
  EmailBody_ticket_replied_ru?: string
  EmailSubject_ticket_replied_ja?: string
  EmailBody_ticket_replied_ja?: string
  EmailSubject_ticket_replied_vi?: string
  EmailBody_ticket_replied_vi?: string

  // channel_disabled
  EmailSubject_channel_disabled_tr?: string
  EmailBody_channel_disabled_tr?: string
  EmailSubject_channel_disabled_en?: string
  EmailBody_channel_disabled_en?: string
  EmailSubject_channel_disabled_zh_CN?: string
  EmailBody_channel_disabled_zh_CN?: string
  EmailSubject_channel_disabled_zh_TW?: string
  EmailBody_channel_disabled_zh_TW?: string
  EmailSubject_channel_disabled_fr?: string
  EmailBody_channel_disabled_fr?: string
  EmailSubject_channel_disabled_ru?: string
  EmailBody_channel_disabled_ru?: string
  EmailSubject_channel_disabled_ja?: string
  EmailBody_channel_disabled_ja?: string
  EmailSubject_channel_disabled_vi?: string
  EmailBody_channel_disabled_vi?: string
  WorkerUrl: string
  WorkerValidKey: string
  WorkerAllowHttpImageRequestEnabled: boolean
  LogConsumeEnabled: boolean
  'performance_setting.disk_cache_enabled': boolean
  'performance_setting.disk_cache_threshold_mb': number
  'performance_setting.disk_cache_max_size_mb': number
  'performance_setting.disk_cache_path': string
  'performance_setting.monitor_enabled': boolean
  'performance_setting.monitor_cpu_threshold': number
  'performance_setting.monitor_memory_threshold': number
  'performance_setting.monitor_disk_threshold': number
  'perf_metrics_setting.enabled': boolean
  'perf_metrics_setting.flush_interval': number
  'perf_metrics_setting.bucket_time': 'hour' | 'minute' | '5min'
  'perf_metrics_setting.retention_days': number
  // Auto Model: the virtual "auto" model and its routing configuration.
  'auto_model_setting.enabled': boolean
  'auto_model_setting.routing_model': string
  'auto_model_setting.rankings': string
  'auto_model_setting.system_prompt': string
  'auto_model_setting.default_budget_tokens': number
  'relay_fallback_setting.enable_fallback': boolean
  'relay_fallback_setting.fallback_models': string
  'relay_fallback_setting.fallback_chat_models'?: string
  'relay_fallback_setting.fallback_image_models'?: string
  'relay_fallback_setting.fallback_tts_models'?: string
  'relay_fallback_setting.fallback_stt_models'?: string
  'relay_fallback_setting.fallback_video_models'?: string
  'relay_fallback_setting.fallback_system_prompt': string
  'relay_fallback_setting.fallback_excluded_channels'?: string
  'relay_fallback_setting.first_token_timeout_seconds'?: number
  'user_blocklist_setting.enabled': boolean
  'user_blocklist_setting.allow_channels': boolean
  'user_blocklist_setting.allow_models': boolean
  'ticket_setting.enabled'?: boolean
  'ticket_setting.live_support_enabled'?: boolean
  'ticket_setting.notify_admin_on_new_ticket'?: boolean
  'ticket_setting.notify_user_on_reply'?: boolean
  'ticket_setting.ai_assistant_enabled'?: boolean
  'ticket_setting.ai_assistant_model'?: string
  'ticket_setting.ai_assistant_system_prompt'?: string
  'ticket_setting.media_max_global_gb'?: number
  'ticket_setting.media_max_per_ticket_mb'?: number
  'ticket_setting.guest_daily_create_limit'?: number
  'ticket_setting.authenticated_daily_create_limit'?: number
  'ticket_setting.create_cooldown_seconds'?: number
  'byog_setting.enabled'?: boolean
  'online_search_setting.engine'?: string
  'online_search_setting.searxng_url'?: string
  'online_search_setting.searxng_engines'?: string
  'online_search_setting.price_per_search'?: number
  'online_search_setting.max_searches'?: number
  'artificial_analysis_setting.api_key'?: string
  'artificial_analysis_setting.sync_interval_minutes'?: number
  'artificial_analysis_setting.daily_limit'?: number
  'anonymous_api_setting.enabled'?: boolean
  'anonymous_api_setting.minute_limit'?: number
  'anonymous_api_setting.hour_limit'?: number
  'anonymous_api_setting.day_limit'?: number
  'anonymous_api_setting.models'?: string

  // Discord Bot. These keys must be declared here as well: the options fetcher
  // only converts a stored value to its JavaScript type when the key exists in
  // the section defaults, so an undeclared boolean arrives as the string
  // "false" - which is truthy and failed form validation.
  'discord_bot.enabled'?: boolean
  'discord.enabled'?: boolean
  'discord_bot.token_configured'?: boolean
  'discord_bot.bot_name'?: string
  'discord_bot.prefix'?: string
  'discord_bot.status'?: string
  'discord_bot.language'?: string
  'discord_bot.embed_color'?: string
  'discord_bot.ai_system_prompt'?: string
  'discord_bot.rpc_enabled'?: boolean
  'discord_bot.rpc_app_id'?: string
  'discord_bot.rpc_details'?: string
  'discord_bot.rpc_state'?: string
  'discord_bot.rpc_large_image'?: string
  'discord_bot.rpc_large_text'?: string
  'discord_bot.rpc_small_image'?: string
  'discord_bot.rpc_small_text'?: string
  'discord_bot.auto_reply_channel_id'?: string
  'discord_bot.chat_channel_id'?: string
  'discord_bot.image_channel_id'?: string
  'discord_bot.video_channel_id'?: string
  'discord_bot.auto_reply_model'?: string
  'discord_bot.image_model'?: string
  'discord_bot.video_enabled'?: boolean
  'discord_bot.video_model'?: string
  'discord_bot.only_linked_accounts'?: boolean
  'discord_bot.dm_enabled'?: boolean
  'discord_bot.guild_id'?: string
  'discord_bot.chat_role_ids'?: string
  'discord_bot.image_role_ids'?: string
  'discord_bot.video_role_ids'?: string
  'discord_bot.dm_role_ids'?: string
  // Playground & studio: media models, tool toggles and web search surfaces.
  'playground_setting.web_search_playground_enabled'?: boolean
  'playground_setting.web_search_discord_enabled'?: boolean
  'playground_setting.web_search_live_enabled'?: boolean
  'playground_setting.web_search_blog_enabled'?: boolean
  'playground_setting.web_search_studio_enabled'?: boolean
  'playground_setting.image_enabled'?: boolean
  /** JSON list of image models with the options of every model. */
  'playground_setting.image_models'?: string
  'playground_setting.image_model'?: string
  'playground_setting.image_sizes'?: string
  'playground_setting.image_default_size'?: string
  'playground_setting.image_qualities'?: string
  'playground_setting.image_default_quality'?: string
  'playground_setting.image_default_count'?: number
  'playground_setting.video_enabled'?: boolean
  /** JSON list of video models with the options of every model. */
  'playground_setting.video_models'?: string
  'playground_setting.video_model'?: string
  'playground_setting.video_durations'?: string
  'playground_setting.video_default_duration'?: number
  'playground_setting.video_min_duration'?: number
  'playground_setting.video_max_duration'?: number
  'playground_setting.video_ratios'?: string
  'playground_setting.video_default_ratio'?: string
  'playground_setting.video_qualities'?: string
  'playground_setting.video_default_quality'?: string
  'playground_setting.video_reference_image'?: boolean
  'playground_setting.studio_enabled'?: boolean
  'playground_setting.studio_default_model'?: string
  'playground_setting.playground_default_model'?: string
  'playground_setting.playground_hidden_models'?: string
  'playground_setting.studio_discord_gate_models'?: string
  'playground_setting.studio_discord_gate_regex'?: string
  'playground_setting.studio_discord_gate_invite_url'?: string
  'playground_setting.studio_discord_gate_guild_id'?: string
  'playground_setting.prompt_optimizer_enabled'?: boolean
  'playground_setting.prompt_optimizer_model'?: string
  'playground_setting.prompt_optimizer_system_prompt'?: string
  'playground_setting.code_execution_enabled'?: boolean
  'playground_setting.code_exec_use_server_ip'?: boolean
  'playground_setting.code_exec_source_ip_pool'?: string
  'playground_setting.code_exec_per_container_swap_mb'?: number
  'playground_setting.code_exec_per_container_ram_mb'?: number
  'playground_setting.code_exec_per_container_storage_mb'?: number
  'playground_setting.code_exec_per_container_cpu_percent'?: number
  'playground_setting.code_exec_upload_bandwidth_value'?: number
  'playground_setting.code_exec_upload_bandwidth_unit'?: SandboxBandwidthUnit
  'playground_setting.code_exec_download_bandwidth_value'?: number
  'playground_setting.code_exec_download_bandwidth_unit'?: SandboxBandwidthUnit
  'playground_setting.code_exec_timeout_value'?: number
  'playground_setting.code_exec_timeout_unit'?: string
  'playground_setting.code_exec_global_max_ram_mb'?: number
  'playground_setting.code_exec_global_max_storage_mb'?: number
  'playground_setting.code_exec_global_max_cpu_percent'?: number
  'playground_setting.playground_downloads_max_global_gb'?: number
  'playground_setting.playground_downloads_retention_hours'?: number
  // Server-side video storage quota, retention and expiry warning.
  'video_storage_setting.max_video_quota_bytes'?: number
  'video_storage_setting.retention_days'?: number
  'video_storage_setting.expiry_warn_days_before'?: number
  'video_storage_setting.max_video_asset_bytes'?: number
  'video_storage_setting.watermark_enabled'?: boolean
  'video_storage_setting.watermark_config'?: string
}

export type SecuritySettings = {
  ModelRequestRateLimitEnabled: boolean
  ModelRequestRateLimitCount: number
  ModelRequestRateLimitSuccessCount: number
  ModelRequestRateLimitDurationMinutes: number
  ModelRequestConcurrencyGroup?: string
  ModelRequestConcurrency?: number
  ModelRequestRateLimitGroup: string
  ModelWindowRules: string
  CheckSensitiveEnabled: boolean
  SensitiveWords: string
  ModerationEnabled: boolean
  ModerationModels: string
  ModerationPassThroughEnabled?: boolean
  ModerationExemptModels?: string
  ModerationExemptGroups?: string
  ModerationExemptUsers?: string
  SensitiveExemptModels?: string
  SensitiveExemptGroups?: string
  SensitiveExemptUsers?: string
  'fetch_setting.enable_ssrf_protection': boolean
  'fetch_setting.allow_private_ip': boolean
  'fetch_setting.domain_filter_mode': boolean
  'fetch_setting.ip_filter_mode': boolean
  'fetch_setting.domain_list': string[]
  'fetch_setting.ip_list': string[]
  'fetch_setting.allowed_ports': number[]
  'fetch_setting.apply_ip_filter_for_domain': boolean
  'token_setting.max_user_tokens': number
}

export type UpstreamChannel = {
  id: number
  name: string
  base_url: string
  status: number
  type?: number
}

export type RatioType =
  | 'model_ratio'
  | 'completion_ratio'
  | 'cache_ratio'
  | 'create_cache_ratio'
  | 'image_ratio'
  | 'audio_ratio'
  | 'audio_completion_ratio'
  | 'model_price'
  | 'billing_mode'
  | 'billing_expr'

export type RatioDifference = {
  current: number | string | null
  upstreams: Record<string, number | string | 'same'>
  confidence: Record<string, boolean>
}

export type DifferencesMap = Record<
  string,
  Partial<Record<RatioType, RatioDifference>>
>

export type UpstreamChannelsResponse = {
  success: boolean
  message: string
  data: UpstreamChannel[]
}

export type UpstreamConfig = {
  id: number
  name: string
  base_url: string
  endpoint: string
}

export type FetchUpstreamRatiosRequest = {
  upstreams: UpstreamConfig[]
  timeout: number
}

export type TestResult = {
  name: string
  status: 'success' | 'error'
  error?: string
}

export type UpstreamRatiosResponse = {
  success: boolean
  message: string
  data: {
    differences: DifferencesMap
    test_results: TestResult[]
  }
}
