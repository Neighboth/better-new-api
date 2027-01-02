import { RelayFallbackSection } from '../general/relay-fallback-section'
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
import { SystemBehaviorSection } from '../general/system-behavior-section'
import { EmailSettingsSection } from '../integrations/email-settings-section'
import { MonitoringSettingsSection } from '../integrations/monitoring-settings-section'
import { WorkerSettingsSection } from '../integrations/worker-settings-section'
import { LogSettingsSection } from '../maintenance/log-settings-section'
import { PerformanceSection } from '../maintenance/performance-section'
import { SystemFilesSection } from '../maintenance/system-files-section'
import { UpdateCheckerSection } from '../maintenance/update-checker-section'
import type { OperationsSettings } from '../types'
import { createSectionRegistry } from '../utils/section-registry'
import { AnonymousAPISettingsSection } from './anonymous-api-settings-section'
import { ArtificialAnalysisSettingsSection } from './artificial-analysis-settings-section'
import { AutoModelSettingsSection } from './auto-model-settings-section'
import { ByogSettingsSection } from './byog-settings-section'
import { DiscordBotSettingsSection } from './discord-bot-settings-section'
import { OnlineSearchSettingsSection } from './online-search-settings-section'
import { PlaygroundSettingsSection } from './playground-settings-section'
import { ProxySettingsSection } from './proxy-settings-section'
import { TicketSettingsSection } from './ticket-settings-section'
import { VideoStorageSettingsSection } from './video-storage-settings-section'

/**
 * Reads the rankings of the Auto Model.
 *
 * The option holds a JSON object of ordered model lists; a value that is not
 * that object (an installation that never saved the card) is an empty map, so
 * the router uses the general ranking instead of failing on a parse error.
 */
function parseAutoModelRankings(raw: unknown): Record<string, string[]> {
  if (typeof raw !== 'string' || raw.trim() === '') return {}
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {}
    }
    const result: Record<string, string[]> = {}
    for (const [key, value] of Object.entries(
      parsed as Record<string, unknown>
    )) {
      if (!Array.isArray(value)) continue
      result[key] = value
        .map((entry) => (typeof entry === 'string' ? entry.trim() : ''))
        .filter(Boolean)
    }
    return result
  } catch {
    return {}
  }
}

const OPERATIONS_SECTIONS = [
  {
    id: 'behavior',
    titleKey: 'System Behavior',
    build: (settings: OperationsSettings) => (
      <SystemBehaviorSection
        defaultValues={{
          DefaultCollapseSidebar: settings.DefaultCollapseSidebar,
          DemoSiteEnabled: settings.DemoSiteEnabled,
          SelfUseModeEnabled: settings.SelfUseModeEnabled,
          ModelsAPIRequireKey: settings.ModelsAPIRequireKey ?? true,
        }}
      />
    ),
  },
  {
    id: 'relay-fallback',
    titleKey: 'Relay Fallback',
    build: (settings: OperationsSettings) => (
      <RelayFallbackSection
        defaultValues={{
          enable_fallback:
            settings['relay_fallback_setting.enable_fallback'] ?? false,
          fallback_models:
            settings['relay_fallback_setting.fallback_models'] ?? '',
          fallback_chat_models:
            settings['relay_fallback_setting.fallback_chat_models'] ?? '',
          fallback_image_models:
            settings['relay_fallback_setting.fallback_image_models'] ?? '',
          fallback_tts_models:
            settings['relay_fallback_setting.fallback_tts_models'] ?? '',
          fallback_stt_models:
            settings['relay_fallback_setting.fallback_stt_models'] ?? '',
          fallback_video_models:
            settings['relay_fallback_setting.fallback_video_models'] ?? '',
          fallback_system_prompt:
            settings['relay_fallback_setting.fallback_system_prompt'] ?? '',
          fallback_excluded_channels:
            settings['relay_fallback_setting.fallback_excluded_channels'] ?? '',
          first_token_timeout_seconds:
            Number(
              settings['relay_fallback_setting.first_token_timeout_seconds']
            ) || 0,
        }}
      />
    ),
  },
  {
    id: 'auto-model',
    titleKey: 'Auto Model',
    build: (settings: OperationsSettings) => (
      <AutoModelSettingsSection
        defaultValues={{
          enabled: settings['auto_model_setting.enabled'] ?? false,
          routingModel: settings['auto_model_setting.routing_model'] ?? '',
          rankings: parseAutoModelRankings(
            settings['auto_model_setting.rankings']
          ),
          systemPrompt: settings['auto_model_setting.system_prompt'] ?? '',
          defaultBudgetTokens:
            settings['auto_model_setting.default_budget_tokens'] ?? 0,
        }}
      />
    ),
  },
  {
    id: 'ticket',
    titleKey: 'Support & Tickets',
    build: (settings: OperationsSettings) => (
      <TicketSettingsSection
        defaultValues={{
          enabled: settings['ticket_setting.enabled'] ?? true,
          liveSupportEnabled:
            settings['ticket_setting.live_support_enabled'] ?? true,
          notifyAdminOnNewTicket:
            settings['ticket_setting.notify_admin_on_new_ticket'] ?? true,
          notifyUserOnReply:
            settings['ticket_setting.notify_user_on_reply'] ?? true,
          aiAssistantEnabled:
            settings['ticket_setting.ai_assistant_enabled'] ?? true,
          aiAssistantModel:
            settings['ticket_setting.ai_assistant_model'] ?? 'gemini-1.5-flash',
          aiAssistantSystemPrompt:
            settings['ticket_setting.ai_assistant_system_prompt'] ??
            'You are a helpful customer support agent for our API platform. Use markdown and BUTTON[Text](url) when directing users to external links.',
          mediaMaxGlobalGB: Number(
            settings['ticket_setting.media_max_global_gb'] ?? 50
          ),
          mediaMaxPerTicketMB: Number(
            settings['ticket_setting.media_max_per_ticket_mb'] ?? 500
          ),
          guestDailyCreateLimit: Number(
            settings['ticket_setting.guest_daily_create_limit'] ?? 10
          ),
          authenticatedDailyCreateLimit: Number(
            settings['ticket_setting.authenticated_daily_create_limit'] ?? 20
          ),
          createCooldownSeconds: Number(
            settings['ticket_setting.create_cooldown_seconds'] ?? 30
          ),
        }}
      />
    ),
  },
  {
    id: 'byog',
    titleKey: 'BYOG Management',
    build: (settings: OperationsSettings) => (
      <ByogSettingsSection
        defaultValues={{
          enabled: settings['byog_setting.enabled'] ?? true,
        }}
      />
    ),
  },
  {
    id: 'online-search',
    titleKey: 'Web Search',
    build: (settings: OperationsSettings) => (
      <OnlineSearchSettingsSection
        defaultValues={{
          engine: settings['online_search_setting.engine'],
          searxngUrl: settings['online_search_setting.searxng_url'] ?? '',
          searxngEngines:
            settings['online_search_setting.searxng_engines'] ?? '',
          onlineSearchPrice: Number(
            settings['online_search_setting.price_per_search'] ?? 0
          ),
          onlineSearchMax: Number(
            settings['online_search_setting.max_searches'] ?? 5
          ),
          playgroundEnabled:
            settings['playground_setting.web_search_playground_enabled'] ??
            false,
          discordEnabled:
            settings['playground_setting.web_search_discord_enabled'] ?? false,
          liveEnabled:
            settings['playground_setting.web_search_live_enabled'] ?? false,
          blogEnabled:
            settings['playground_setting.web_search_blog_enabled'] ?? false,
          studioEnabled:
            settings['playground_setting.web_search_studio_enabled'] ?? false,
        }}
      />
    ),
  },
  {
    id: 'artificial-analysis',
    titleKey: 'Artificial Analysis',
    build: (settings: OperationsSettings) => (
      <ArtificialAnalysisSettingsSection
        defaultValues={{
          apiKey: String(settings['artificial_analysis_setting.api_key'] ?? ''),
          syncIntervalMinutes: Number(
            settings['artificial_analysis_setting.sync_interval_minutes'] ?? 30
          ),
          dailyLimit: Number(
            settings['artificial_analysis_setting.daily_limit'] ?? 90
          ),
        }}
      />
    ),
  },
  {
    id: 'anonymous-api',
    titleKey: 'Anonymous API',
    build: (settings: OperationsSettings) => (
      <AnonymousAPISettingsSection
        defaultValues={{
          enabled: Boolean(settings['anonymous_api_setting.enabled'] ?? false),
          minuteLimit: Number(
            settings['anonymous_api_setting.minute_limit'] ?? 10
          ),
          hourLimit: Number(
            settings['anonymous_api_setting.hour_limit'] ?? 100
          ),
          dayLimit: Number(settings['anonymous_api_setting.day_limit'] ?? 500),
          models: String(settings['anonymous_api_setting.models'] ?? '[]'),
        }}
      />
    ),
  },
  {
    id: 'playground',
    titleKey: 'Playground & Studio',
    build: (settings: OperationsSettings) => (
      <PlaygroundSettingsSection
        defaultValues={{
          ...playgroundDefaults(settings),
        }}
      />
    ),
  },
  {
    id: 'video-storage',
    titleKey: 'Video Storage',
    build: (settings: OperationsSettings) => (
      <VideoStorageSettingsSection
        defaultValues={{
          maxVideoQuotaBytes: Number(
            settings['video_storage_setting.max_video_quota_bytes'] ??
              1073741824
          ),
          retentionDays: Number(
            settings['video_storage_setting.retention_days'] ?? 30
          ),
          expiryWarnDaysBefore: Number(
            settings['video_storage_setting.expiry_warn_days_before'] ?? 3
          ),
          maxVideoAssetBytes: Number(
            settings['video_storage_setting.max_video_asset_bytes'] ?? 536870912
          ),
          watermarkEnabled: Boolean(
            settings['video_storage_setting.watermark_enabled'] ?? false
          ),
          watermarkConfig: String(
            settings['video_storage_setting.watermark_config'] ?? ''
          ),
        }}
      />
    ),
  },
  {
    id: 'discord-bot',
    titleKey: 'Discord Bot',
    build: (settings: OperationsSettings) => (
      <DiscordBotSettingsSection
        key={String(settings['discord.enabled'])}
        defaultValues={{
          enabled: settings['discord_bot.enabled'] ?? false,
          oauthEnabled: settings['discord.enabled'] === true,
          tokenConfigured: settings['discord_bot.token_configured'] === true,
          botName: settings['discord_bot.bot_name'] ?? 'MyAIBot',
          prefix: settings['discord_bot.prefix'] ?? '!',
          status: settings['discord_bot.status'] ?? 'Ready to help',
          language: settings['discord_bot.language'] ?? 'en',
          embedColor: settings['discord_bot.embed_color'] ?? '#00ff00',
          aiSystemPrompt:
            settings['discord_bot.ai_system_prompt'] ??
            'You are a helpful AI assistant.',
          rpgEnabled: settings['discord_bot.rpc_enabled'] ?? true,
          rpcAppId: settings['discord_bot.rpc_app_id'] ?? '',
          rpcDetails: settings['discord_bot.rpc_details'] ?? '',
          rpcState: settings['discord_bot.rpc_state'] ?? '',
          rpcLargeImage: settings['discord_bot.rpc_large_image'] ?? '',
          rpcLargeText: settings['discord_bot.rpc_large_text'] ?? '',
          rpcSmallImage: settings['discord_bot.rpc_small_image'] ?? '',
          rpcSmallText: settings['discord_bot.rpc_small_text'] ?? '',
          autoReplyChannelId:
            settings['discord_bot.auto_reply_channel_id'] ?? '',
          chatChannelId: settings['discord_bot.chat_channel_id'] ?? '',
          imageChannelId: settings['discord_bot.image_channel_id'] ?? '',
          videoChannelId: settings['discord_bot.video_channel_id'] ?? '',
          autoReplyModel: settings['discord_bot.auto_reply_model'] ?? '',
          imageModel: settings['discord_bot.image_model'] ?? '',
          videoEnabled: settings['discord_bot.video_enabled'] ?? false,
          videoModel: settings['discord_bot.video_model'] ?? '',
          onlyLinkedAccounts:
            settings['discord_bot.only_linked_accounts'] ?? false,
          dmEnabled: settings['discord_bot.dm_enabled'] ?? true,
          guildId: settings['discord_bot.guild_id'] ?? '',
          chatRoleIds: settings['discord_bot.chat_role_ids'] ?? '',
          imageRoleIds: settings['discord_bot.image_role_ids'] ?? '',
          videoRoleIds: settings['discord_bot.video_role_ids'] ?? '',
          dmRoleIds: settings['discord_bot.dm_role_ids'] ?? '',
        }}
      />
    ),
  },
  {
    id: 'proxy-settings',
    titleKey: 'Proxy Settings',
    build: (settings: OperationsSettings) => (
      <ProxySettingsSection
        defaultValues={{
          ProxyPoolEnabled: settings.ProxyPoolEnabled ?? true,
          ProxyAutoTestIntervalMinutes: settings.ProxyAutoTestIntervalMinutes
            ? Number(settings.ProxyAutoTestIntervalMinutes)
            : 60,
          ProxyAutoDisableUnhealthy:
            settings.ProxyAutoDisableUnhealthy ?? false,
          ProxySourceRefreshEnabled: settings.ProxySourceRefreshEnabled ?? true,
        }}
      />
    ),
  },
  {
    id: 'files',
    titleKey: 'Files Manager',
    build: () => <SystemFilesSection />,
  },
  {
    id: 'alerts',
    titleKey: 'Monitoring & Alerts',
    build: (settings: OperationsSettings) => (
      <MonitoringSettingsSection
        defaultValues={{
          QuotaRemindThreshold: settings.QuotaRemindThreshold,
          'perf_metrics_setting.enabled':
            settings['perf_metrics_setting.enabled'] ?? true,
          'perf_metrics_setting.flush_interval':
            settings['perf_metrics_setting.flush_interval'] ?? 5,
          'perf_metrics_setting.bucket_time':
            settings['perf_metrics_setting.bucket_time'] ?? 'hour',
          'perf_metrics_setting.retention_days':
            settings['perf_metrics_setting.retention_days'] ?? 0,
        }}
      />
    ),
  },
  {
    id: 'email',
    titleKey: 'SMTP Email',
    build: (settings: OperationsSettings) => (
      <EmailSettingsSection defaultValues={settings as any} />
    ),
  },
  {
    id: 'worker',
    titleKey: 'Worker Proxy',
    build: (settings: OperationsSettings) => (
      <WorkerSettingsSection
        defaultValues={{
          WorkerUrl: settings.WorkerUrl,
          WorkerValidKey: settings.WorkerValidKey,
          WorkerAllowHttpImageRequestEnabled:
            settings.WorkerAllowHttpImageRequestEnabled,
        }}
      />
    ),
  },
  {
    id: 'logs',
    titleKey: 'Log Maintenance',
    build: (settings: OperationsSettings) => (
      <LogSettingsSection
        defaultEnabled={Boolean(settings.LogConsumeEnabled)}
      />
    ),
  },
  {
    id: 'performance',
    titleKey: 'Performance',
    build: (settings: OperationsSettings) => (
      <PerformanceSection
        defaultValues={{
          'performance_setting.disk_cache_enabled':
            settings['performance_setting.disk_cache_enabled'] ?? false,
          'performance_setting.disk_cache_threshold_mb':
            settings['performance_setting.disk_cache_threshold_mb'] ?? 10,
          'performance_setting.disk_cache_max_size_mb':
            settings['performance_setting.disk_cache_max_size_mb'] ?? 1024,
          'performance_setting.disk_cache_path':
            settings['performance_setting.disk_cache_path'] ?? '',
          'performance_setting.monitor_enabled':
            settings['performance_setting.monitor_enabled'] ?? false,
          'performance_setting.monitor_cpu_threshold':
            settings['performance_setting.monitor_cpu_threshold'] ?? 90,
          'performance_setting.monitor_memory_threshold':
            settings['performance_setting.monitor_memory_threshold'] ?? 90,
          'performance_setting.monitor_disk_threshold':
            settings['performance_setting.monitor_disk_threshold'] ?? 95,
        }}
      />
    ),
  },
  {
    id: 'update-checker',
    titleKey: 'System maintenance',
    build: (
      _settings: OperationsSettings,
      currentVersion?: string | null,
      startTime?: number | null
    ) => (
      <UpdateCheckerSection
        currentVersion={currentVersion}
        startTime={startTime}
      />
    ),
  },
] as const

export type OperationsSectionId = (typeof OPERATIONS_SECTIONS)[number]['id']

const operationsRegistry = createSectionRegistry<
  OperationsSectionId,
  OperationsSettings,
  [string | null | undefined, number | null | undefined]
>({
  sections: OPERATIONS_SECTIONS,
  defaultSection: 'behavior',
  basePath: '/system-settings/operations',
  urlStyle: 'path',
})

export const OPERATIONS_SECTION_IDS = operationsRegistry.sectionIds
export const OPERATIONS_DEFAULT_SECTION = operationsRegistry.defaultSection
export const getOperationsSectionNavItems =
  operationsRegistry.getSectionNavItems
export const getOperationsSectionContent = operationsRegistry.getSectionContent
export const getOperationsSectionMeta = operationsRegistry.getSectionMeta

/**
 * Builds the defaults of the playground / studio card.
 *
 * The media models are stored as a JSON list per mode (`image_models`,
 * `video_models`). Installations configured before that list existed only have
 * the single-model values; those become the first entry so the card opens with
 * the configuration the operator knows.
 */
function playgroundDefaults(settings: OperationsSettings) {
  const parseModels = (raw: unknown) => {
    if (typeof raw !== 'string' || raw.trim() === '') return undefined
    try {
      const parsed = JSON.parse(raw)
      return Array.isArray(parsed) ? parsed : undefined
    } catch {
      return undefined
    }
  }

  return {
    imageEnabled: settings['playground_setting.image_enabled'] ?? true,
    imageModels: parseModels(settings['playground_setting.image_models']),
    imageModel: settings['playground_setting.image_model'] ?? '',
    imageSizes:
      settings['playground_setting.image_sizes'] ??
      '1024x1024,1024x1792,1792x1024',
    imageQualities:
      settings['playground_setting.image_qualities'] ?? 'standard,hd',
    imageDefaultSize:
      settings['playground_setting.image_default_size'] ?? '1024x1024',
    imageDefaultQuality:
      settings['playground_setting.image_default_quality'] ?? 'standard',
    imageDefaultCount: Number(
      settings['playground_setting.image_default_count'] ?? 1
    ),
    videoEnabled: settings['playground_setting.video_enabled'] ?? false,
    videoModels: parseModels(settings['playground_setting.video_models']),
    videoModel: settings['playground_setting.video_model'] ?? '',
    videoDurations: settings['playground_setting.video_durations'] ?? '5,10',
    videoRatios: settings['playground_setting.video_ratios'] ?? '16:9,9:16,1:1',
    videoQualities:
      settings['playground_setting.video_qualities'] ?? 'standard,high',
    videoDefaultRatio:
      settings['playground_setting.video_default_ratio'] ?? '16:9',
    videoDefaultQuality:
      settings['playground_setting.video_default_quality'] ?? 'standard',
    videoReferenceImage:
      settings['playground_setting.video_reference_image'] ?? true,
    studioEnabled: settings['playground_setting.studio_enabled'] ?? true,
    studioDefaultModel:
      settings['playground_setting.studio_default_model'] ?? '',
    playgroundDefaultModel:
      settings['playground_setting.playground_default_model'] ?? '',
    playgroundHiddenModels: (
      parseModels(settings['playground_setting.playground_hidden_models']) ?? []
    )
      .map((m) => (typeof m === 'string' ? m.trim() : ''))
      .filter(Boolean),
    promptOptimizerEnabled:
      settings['playground_setting.prompt_optimizer_enabled'] ?? false,
    promptOptimizerModel:
      settings['playground_setting.prompt_optimizer_model'] ?? '',
    promptOptimizerSystemPrompt:
      settings['playground_setting.prompt_optimizer_system_prompt'] ??
      'You are a professional video generation prompt optimizer and safety enhancer. Rewrite the given prompt into safe, detailed, cinematic English that generative video AI models accept without content violations. Describe camera movement, lighting, visual details, and style cleanly and vividly. CRITICAL REQUIREMENT: If the prompt contains any dialogue, spoken quotes, or speech lines, DO NOT translate the spoken dialogue - keep all spoken words/quotes in Turkish exactly as written. Output ONLY the optimized prompt text without any introductory text, explanation, or quotes around the prompt.',
    studioDiscordGateModels:
      settings['playground_setting.studio_discord_gate_models'] ?? '',
    studioDiscordGateRegex:
      settings['playground_setting.studio_discord_gate_regex'] ?? '',
    studioDiscordGateInviteUrl:
      settings['playground_setting.studio_discord_gate_invite_url'] ?? '',
    studioDiscordGateGuildId:
      settings['playground_setting.studio_discord_gate_guild_id'] ?? '',
    codeExecutionEnabled:
      settings['playground_setting.code_execution_enabled'] ?? true,
    codeExecUseServerIP:
      settings['playground_setting.code_exec_use_server_ip'] ?? true,
    codeExecSourceIPPool:
      settings['playground_setting.code_exec_source_ip_pool'] ?? '',
    codeExecPerContainerSwapMB: Number(
      settings['playground_setting.code_exec_per_container_swap_mb'] ?? 0
    ),
    codeExecPerContainerRAMMB: Number(
      settings['playground_setting.code_exec_per_container_ram_mb'] ?? 256
    ),
    codeExecPerContainerStorageMB: Number(
      settings['playground_setting.code_exec_per_container_storage_mb'] ?? 128
    ),
    codeExecPerContainerCPUPercent: Number(
      settings['playground_setting.code_exec_per_container_cpu_percent'] ?? 50
    ),
    codeExecTimeoutValue: Number(
      settings['playground_setting.code_exec_timeout_value'] ?? 30
    ),
    codeExecUploadBandwidthValue: Number(
      settings['playground_setting.code_exec_upload_bandwidth_value'] ?? 1024
    ),
    codeExecUploadBandwidthUnit:
      settings['playground_setting.code_exec_upload_bandwidth_unit'] ?? 'KiB/s',
    codeExecDownloadBandwidthValue: Number(
      settings['playground_setting.code_exec_download_bandwidth_value'] ?? 1024
    ),
    codeExecDownloadBandwidthUnit:
      settings['playground_setting.code_exec_download_bandwidth_unit'] ??
      'KiB/s',
    codeExecTimeoutUnit:
      (settings['playground_setting.code_exec_timeout_unit'] as
        | 'seconds'
        | 'minutes'
        | 'hours') ?? 'seconds',
    codeExecGlobalMaxRAMMB: Number(
      settings['playground_setting.code_exec_global_max_ram_mb'] ?? 2048
    ),
    codeExecGlobalMaxStorageMB: Number(
      settings['playground_setting.code_exec_global_max_storage_mb'] ?? 2048
    ),
    codeExecGlobalMaxCPUPercent: Number(
      settings['playground_setting.code_exec_global_max_cpu_percent'] ?? 80
    ),
    playgroundDownloadsMaxGlobalGB: Number(
      settings['playground_setting.playground_downloads_max_global_gb'] ?? 20
    ),
    playgroundDownloadsRetentionHours: Number(
      settings['playground_setting.playground_downloads_retention_hours'] ?? 72
    ),
    discordBotEnabled:
      settings['discord.enabled'] === true &&
      settings['discord_bot.enabled'] === true &&
      settings['discord_bot.token_configured'] === true,
  }
}
