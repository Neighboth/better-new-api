import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { MultiSelect } from '@/components/multi-select'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
import { api } from '@/lib/api'

import {
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

const SITE_LANGUAGES = [
  { value: 'en', label: 'English (en)' },
  { value: 'tr', label: 'Türkçe (tr)' },
  { value: 'zh', label: '简体中文 (zh)' },
  { value: 'zh-TW', label: '繁體中文 (zh-TW)' },
  { value: 'fr', label: 'Français (fr)' },
  { value: 'ru', label: 'Русский (ru)' },
  { value: 'ja', label: '日本語 (ja)' },
  { value: 'vi', label: 'Tiếng Việt (vi)' },
] as const

type DiscordOption = { id: string; name: string }

function normalizeLanguage(value?: string) {
  const normalized = (value ?? '').trim().toLowerCase().replace('_', '-')
  if (normalized === 'zh' || normalized === 'zh-cn') return 'zh'
  if (normalized === 'zh-tw') return 'zh-TW'
  const match = SITE_LANGUAGES.find((language) => language.value === normalized)
  return match ? match.value : 'en'
}

function parseIdList(value?: string) {
  return (value ?? '')
    .split(/[,\s;]+/)
    .map((entry) => entry.trim())
    .filter(Boolean)
}

async function fetchDiscordOptions(path: string, guildId: string) {
  if (!guildId.trim()) return [] as DiscordOption[]
  const res = await api.get<{
    success: boolean
    data?: DiscordOption[]
    code?: string
  }>(path, {
    params: { guild_id: guildId.trim() },
  })
  if (!res.data?.success || !Array.isArray(res.data.data)) {
    throw Object.assign(new Error('Discord resources unavailable'), {
      code: res.data?.code,
    })
  }
  return res.data.data
}

function DiscordChannelField(props: {
  label: string
  description: string
  value: string
  options: DiscordOption[]
  disabled: boolean
  status: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  return (
    <FormItem>
      <FormLabel>{props.label}</FormLabel>
      <Select
        value={props.value}
        disabled={props.disabled}
        onValueChange={(value) => props.onChange(value ?? '')}
      >
        <SelectTrigger aria-label={props.label} className='w-full'>
          <SelectValue placeholder={t('Select a channel')}>
            {props.value
              ? (props.options.find((option) => option.id === props.value)
                  ?.name ?? t('Selected channel is unavailable'))
              : t('Not set')}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value=''>{t('Not set')}</SelectItem>
          {props.options.map((option) => (
            <SelectItem key={option.id} value={option.id}>
              {option.name}
            </SelectItem>
          ))}
          {props.value !== '' &&
            !props.options.some((option) => option.id === props.value) && (
              <SelectItem value={props.value} disabled>
                {t('Selected channel is unavailable')}
              </SelectItem>
            )}
        </SelectContent>
      </Select>
      {props.status && (
        <p role='status' className='text-muted-foreground text-sm'>
          {props.status}
        </p>
      )}
      {!props.disabled &&
        props.value &&
        !props.options.some((option) => option.id === props.value) && (
          <p role='alert' className='text-destructive text-sm'>
            {t('Selected channel is unavailable')}
          </p>
        )}
      <FormDescription>{props.description}</FormDescription>
      <FormMessage />
    </FormItem>
  )
}

function DiscordRoleMultiField(props: {
  label: string
  description: string
  value: string
  options: { value: string; label: string }[]
  disabled: boolean
  status: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const selected = parseIdList(props.value)
  return (
    <FormItem>
      <FormLabel>{props.label}</FormLabel>
      <MultiSelect
        aria-label={props.label}
        disabled={props.disabled}
        options={[
          ...props.options,
          ...selected
            .filter(
              (id) => !props.options.some((option) => option.value === id)
            )
            .map((id) => ({
              value: id,
              label: t('Selected role is unavailable'),
            })),
        ]}
        emptyText={t('No matching items')}
        selected={selected}
        onChange={(ids) => props.onChange(ids.join(','))}
      />
      {props.status && (
        <p role='status' className='text-muted-foreground text-sm'>
          {props.status}
        </p>
      )}
      {!props.disabled &&
        selected.some(
          (id) => !props.options.some((option) => option.value === id)
        ) && (
          <p role='alert' className='text-destructive text-sm'>
            {t('Selected role is unavailable')}
          </p>
        )}
      <FormDescription>{props.description}</FormDescription>
      <FormMessage />
    </FormItem>
  )
}

const schema = z.object({
  enabled: z.boolean(),
  botToken: z.string().optional(),
  botName: z.string().optional(),
  prefix: z.string().optional(),
  status: z.string().optional(),
  language: z.string().optional(),
  embedColor: z.string().optional(),
  aiSystemPrompt: z.string().optional(),
  rpgEnabled: z.boolean(),
  rpcAppId: z.string().optional(),
  rpcDetails: z.string().optional(),
  rpcState: z.string().optional(),
  rpcLargeImage: z.string().optional(),
  rpcLargeText: z.string().optional(),
  rpcSmallImage: z.string().optional(),
  rpcSmallText: z.string().optional(),
  autoReplyChannelId: z.string().optional(),
  chatChannelId: z.string().optional(),
  imageChannelId: z.string().optional(),
  videoChannelId: z.string().optional(),
  autoReplyModel: z.string().optional(),
  imageModel: z.string().optional(),
  videoEnabled: z.boolean(),
  videoModel: z.string().optional(),
  onlyLinkedAccounts: z.boolean(),
  dmEnabled: z.boolean(),
  guildId: z.string().optional(),
  chatRoleIds: z.string().optional(),
  imageRoleIds: z.string().optional(),
  videoRoleIds: z.string().optional(),
  dmRoleIds: z.string().optional(),
})

type Values = z.infer<typeof schema>

export function DiscordBotSettingsSection({
  defaultValues,
}: {
  defaultValues: {
    enabled?: boolean
    oauthEnabled: boolean
    tokenConfigured: boolean
    botName?: string
    prefix?: string
    status?: string
    language?: string
    embedColor?: string
    aiSystemPrompt?: string
    rpgEnabled?: boolean
    rpcAppId?: string
    rpcDetails?: string
    rpcState?: string
    rpcLargeImage?: string
    rpcLargeText?: string
    rpcSmallImage?: string
    rpcSmallText?: string
    autoReplyChannelId?: string
    chatChannelId?: string
    imageChannelId?: string
    videoChannelId?: string
    autoReplyModel?: string
    imageModel?: string
    videoEnabled?: boolean
    videoModel?: string
    onlyLinkedAccounts?: boolean
    dmEnabled?: boolean
    guildId?: string
    chatRoleIds?: string
    imageRoleIds?: string
    videoRoleIds?: string
    dmRoleIds?: string
  }
}) {
  const { t } = useTranslation()
  const updateOption = useUpdateOptionsBulk()
  const oauthEnabled = defaultValues.oauthEnabled

  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: {
      enabled: oauthEnabled && Boolean(defaultValues.enabled),
      botToken: '',
      botName: defaultValues.botName ?? 'MyAIBot',
      prefix: defaultValues.prefix ?? '!',
      status: defaultValues.status ?? 'Ready to help',
      language: normalizeLanguage(defaultValues.language ?? 'en'),
      embedColor: defaultValues.embedColor ?? '#00ff00',
      aiSystemPrompt:
        defaultValues.aiSystemPrompt ?? 'You are a helpful AI assistant.',
      rpgEnabled: defaultValues.rpgEnabled ?? true,
      rpcAppId: defaultValues.rpcAppId ?? '',
      rpcDetails: defaultValues.rpcDetails ?? '',
      rpcState: defaultValues.rpcState ?? '',
      rpcLargeImage: defaultValues.rpcLargeImage ?? '',
      rpcLargeText: defaultValues.rpcLargeText ?? '',
      rpcSmallImage: defaultValues.rpcSmallImage ?? '',
      rpcSmallText: defaultValues.rpcSmallText ?? '',
      autoReplyChannelId: defaultValues.autoReplyChannelId ?? '',
      chatChannelId: defaultValues.chatChannelId ?? '',
      imageChannelId: defaultValues.imageChannelId ?? '',
      videoChannelId: defaultValues.videoChannelId ?? '',
      autoReplyModel: defaultValues.autoReplyModel ?? '',
      imageModel: defaultValues.imageModel ?? '',
      videoEnabled: defaultValues.videoEnabled ?? false,
      videoModel: defaultValues.videoModel ?? '',
      onlyLinkedAccounts: defaultValues.onlyLinkedAccounts ?? false,
      dmEnabled: defaultValues.dmEnabled ?? true,
      guildId: defaultValues.guildId ?? '',
      chatRoleIds: defaultValues.chatRoleIds ?? '',
      imageRoleIds: defaultValues.imageRoleIds ?? '',
      videoRoleIds: defaultValues.videoRoleIds ?? '',
      dmRoleIds: defaultValues.dmRoleIds ?? '',
    },
  })

  const { isDirty, isSubmitting } = form.formState
  const botEnabled = oauthEnabled && form.watch('enabled')
  const { modelOptions, modelEmptyText } = useSiteModelOptions(botEnabled)
  const guildId = (form.watch('guildId') ?? '').trim()
  const guildReady = guildId.length > 0
  const channelsQuery = useQuery({
    queryKey: ['discord-bot', 'channels', guildId],
    queryFn: () =>
      fetchDiscordOptions('/api/option/discord-bot/channels', guildId),
    enabled: botEnabled && guildId.trim().length > 0,
    staleTime: 60_000,
    retry: false,
  })
  const rolesQuery = useQuery({
    queryKey: ['discord-bot', 'roles', guildId],
    queryFn: () =>
      fetchDiscordOptions('/api/option/discord-bot/roles', guildId),
    enabled: botEnabled && guildId.trim().length > 0,
    staleTime: 60_000,
    retry: false,
  })
  const channelOptions = channelsQuery.data ?? []
  const roleOptions = (rolesQuery.data ?? []).map((role) => ({
    value: role.id,
    label: role.name,
  }))
  function resourceStatus(
    query: typeof channelsQuery,
    kind: 'channels' | 'roles'
  ) {
    if (!guildReady) {
      return t('Set a Discord server before using server features')
    }
    if (query.isFetching) return t('Loading Discord resources...')
    if (query.isError) {
      const error = query.error as {
        code?: string
        response?: { status?: number }
      }
      if (
        error.code === 'DISCORD_PERMISSION_DENIED' ||
        error.response?.status === 403
      ) {
        return t('The bot cannot access this server or lacks permission')
      }
      return t(
        'Discord resources could not be loaded. Check the server and bot permissions, then retry.'
      )
    }
    if (!query.data?.length) {
      return kind === 'channels'
        ? t('No accessible channels in this server')
        : t('No accessible roles in this server')
    }
    return ''
  }
  const channelState = {
    disabled: !guildReady || channelsQuery.isFetching || channelsQuery.isError,
    status: resourceStatus(channelsQuery, 'channels'),
  }
  const roleState = {
    disabled: !guildReady || rolesQuery.isFetching || rolesQuery.isError,
    status: resourceStatus(rolesQuery, 'roles'),
  }

  async function onSubmit(values: Values) {
    try {
      if (!oauthEnabled) return
      const token = values.botToken?.trim()
      if (values.enabled && !token && !defaultValues.tokenConfigured) {
        toast.error(
          t('Please enter the Discord bot token before enabling the bot')
        )
        form.setError('botToken', {
          message: t('Bot token is required when the bot is enabled'),
        })
        return
      }
      await updateOption.mutateAsync({
        'discord_bot.enabled': String(values.enabled),
        ...(token ? { 'discord_bot.token': token } : {}),
        'discord_bot.bot_name': values.botName ?? 'MyAIBot',
        'discord_bot.prefix': values.prefix ?? '!',
        'discord_bot.status': values.status ?? 'Ready to help',
        'discord_bot.language': values.language ?? 'en',
        'discord_bot.embed_color': values.embedColor ?? '#00ff00',
        'discord_bot.ai_system_prompt': values.aiSystemPrompt ?? '',
        'discord_bot.rpc_enabled': String(values.rpgEnabled),
        'discord_bot.rpc_app_id': values.rpcAppId ?? '',
        'discord_bot.rpc_details': values.rpcDetails ?? '',
        'discord_bot.rpc_state': values.rpcState ?? '',
        'discord_bot.rpc_large_image': values.rpcLargeImage ?? '',
        'discord_bot.rpc_large_text': values.rpcLargeText ?? '',
        'discord_bot.rpc_small_image': values.rpcSmallImage ?? '',
        'discord_bot.rpc_small_text': values.rpcSmallText ?? '',
        'discord_bot.auto_reply_channel_id': values.autoReplyChannelId ?? '',
        'discord_bot.auto_reply_model': values.autoReplyModel ?? '',
        'discord_bot.chat_channel_id': values.chatChannelId ?? '',
        'discord_bot.image_channel_id': values.imageChannelId ?? '',
        'discord_bot.video_channel_id': values.videoChannelId ?? '',
        'discord_bot.image_model': values.imageModel ?? '',
        'discord_bot.video_enabled': String(values.videoEnabled),
        'discord_bot.video_model': values.videoModel ?? '',
        'discord_bot.only_linked_accounts': String(values.onlyLinkedAccounts),
        'discord_bot.dm_enabled': String(values.dmEnabled),
        'discord_bot.guild_id': values.guildId ?? '',
        'discord_bot.chat_role_ids': values.chatRoleIds ?? '',
        'discord_bot.image_role_ids': values.imageRoleIds ?? '',
        'discord_bot.video_role_ids': values.videoRoleIds ?? '',
        'discord_bot.dm_role_ids': values.dmRoleIds ?? '',
      })
      form.reset({ ...values, botToken: '' })
      toast.success(t('Discord Bot settings saved successfully'))
    } catch {
      toast.error(t('Failed to save Discord Bot settings'))
    }
  }

  return (
    <SettingsSection title={t('Discord Bot Integration')}>
      {!oauthEnabled && (
        <div
          role='alert'
          className='mb-4 rounded-md border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm text-amber-900 dark:text-amber-200'
        >
          {t(
            'Discord OAuth Login is currently disabled. Enable Discord Login in Auth → OAuth to unlock this feature.'
          )}
        </div>
      )}
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <FormField
            control={form.control}
            name='enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable Built-in Discord Bot')}</FormLabel>
                  <FormDescription>
                    {!oauthEnabled
                      ? t(
                          'Discord OAuth Login is currently disabled. Enable Discord Login in Auth → OAuth to unlock this feature.'
                        )
                      : t(
                          'Connect a Discord bot to interact with users, display models menu, generate images, and auto-reply in designated channels.'
                        )}
                  </FormDescription>
                  <FormMessage />
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    disabled={!oauthEnabled}
                    checked={oauthEnabled && field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />

          {botEnabled && (
            <>
              <SettingsFormGrid>
                <FormField
                  control={form.control}
                  name='botToken'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Discord Bot Token')}</FormLabel>
                      <FormControl>
                        <Input
                          type='password'
                          autoComplete='new-password'
                          placeholder={
                            defaultValues.tokenConfigured
                              ? t('Leave blank to keep the existing credential')
                              : 'MTAy...'
                          }
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Bot token from Discord Developer Portal')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='botName'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Bot Name')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='MyAIBot'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Display name of the bot')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='prefix'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Command Prefix')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='!'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Prefix for commands (e.g. !, /, ?)')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='status'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Bot Activity / Status')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='Ready to help'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Activity status text displayed on Discord')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='language'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Default Language')}</FormLabel>
                      <Select
                        value={normalizeLanguage(field.value)}
                        onValueChange={field.onChange}
                      >
                        <FormControl>
                          <SelectTrigger>
                            <SelectValue>
                              {
                                SITE_LANGUAGES.find(
                                  (language) =>
                                    language.value ===
                                    normalizeLanguage(field.value)
                                )?.label
                              }
                            </SelectValue>
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {SITE_LANGUAGES.map((language) => (
                            <SelectItem
                              key={language.value}
                              value={language.value}
                            >
                              {language.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormDescription>
                        {t('Language for bot embed messages and responses')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='embedColor'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Embed Color')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='#00ff00'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Hex color code for Discord rich embeds')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='guildId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Discord Server ID (Guild ID)')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='123456789012345678'
                          {...field}
                          value={field.value ?? ''}
                          onChange={(event) => {
                            field.onChange(event)
                            for (const name of [
                              'autoReplyChannelId',
                              'chatChannelId',
                              'imageChannelId',
                              'videoChannelId',
                              'chatRoleIds',
                              'imageRoleIds',
                              'videoRoleIds',
                              'dmRoleIds',
                            ] as const) {
                              form.setValue(name, '', { shouldDirty: true })
                            }
                            form.setValue('videoEnabled', false, {
                              shouldDirty: true,
                            })
                          }}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Server used to load channel and role dropdowns and to verify DM role permissions'
                        )}
                      </FormDescription>
                      {(channelsQuery.isError || rolesQuery.isError) && (
                        <button
                          type='button'
                          className='text-sm underline'
                          onClick={() => {
                            void channelsQuery.refetch()
                            void rolesQuery.refetch()
                          }}
                        >
                          {t('Retry')}
                        </button>
                      )}
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='autoReplyChannelId'
                  render={({ field }) => (
                    <DiscordChannelField
                      label={t('Auto-Reply Channel ID')}
                      description={t(
                        'Specific Discord Channel ID where the bot automatically replies to all incoming messages'
                      )}
                      value={field.value ?? ''}
                      options={channelOptions}
                      {...channelState}
                      onChange={field.onChange}
                    />
                  )}
                />

                <FormField
                  control={form.control}
                  name='autoReplyModel'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Auto-Reply Model')}</FormLabel>
                      <FormControl>
                        <MultiSelect
                          aria-label={t('Auto-Reply Model')}
                          disabled={!guildReady}
                          options={modelOptions}
                          emptyText={modelEmptyText}
                          selected={field.value ? [field.value] : []}
                          onChange={(ids) => field.onChange(ids.at(-1) ?? '')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('AI Model to use for channel auto-replies')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='chatChannelId'
                  render={({ field }) => (
                    <DiscordChannelField
                      label={t('Chat Channel ID')}
                      description={t(
                        'Channel where normal messages receive AI chat replies'
                      )}
                      value={field.value ?? ''}
                      options={channelOptions}
                      {...channelState}
                      onChange={field.onChange}
                    />
                  )}
                />

                <FormField
                  control={form.control}
                  name='imageChannelId'
                  render={({ field }) => (
                    <DiscordChannelField
                      label={t('Image Channel ID')}
                      description={t(
                        'Channel where plain messages and image commands generate images'
                      )}
                      value={field.value ?? ''}
                      options={channelOptions}
                      {...channelState}
                      onChange={field.onChange}
                    />
                  )}
                />

                <FormField
                  control={form.control}
                  name='videoChannelId'
                  render={({ field }) => (
                    <DiscordChannelField
                      label={t('Video Channel ID')}
                      description={t(
                        'Channel where plain messages and video commands generate videos'
                      )}
                      value={field.value ?? ''}
                      options={channelOptions}
                      {...channelState}
                      onChange={field.onChange}
                    />
                  )}
                />

                <FormField
                  control={form.control}
                  name='imageModel'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Image Model')}</FormLabel>
                      <FormControl>
                        <MultiSelect
                          aria-label={t('Image Model')}
                          disabled={!guildReady}
                          options={modelOptions}
                          emptyText={modelEmptyText}
                          selected={field.value ? [field.value] : []}
                          onChange={(ids) => field.onChange(ids.at(-1) ?? '')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Image model used by the !imagine command. Leave empty to disable image generation.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='videoModel'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Discord Video Model')}</FormLabel>
                      <FormControl>
                        <MultiSelect
                          aria-label={t('Discord Video Model')}
                          disabled={!guildReady}
                          options={modelOptions}
                          emptyText={modelEmptyText}
                          selected={field.value ? [field.value] : []}
                          onChange={(ids) => field.onChange(ids.at(-1) ?? '')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Video model used by the Discord video command')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SettingsFormGrid>

              <FormField
                control={form.control}
                name='videoEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t('Enable Discord Video Generation')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Allow the Discord video command to submit video generation tasks.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        disabled={!guildReady}
                        checked={guildReady && field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              <FormField
                control={form.control}
                name='aiSystemPrompt'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('AI System Prompt')}</FormLabel>
                    <FormControl>
                      <Textarea
                        placeholder='You are a helpful AI assistant.'
                        rows={4}
                        {...field}
                        value={field.value ?? ''}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'System instructions for the AI bot when generating responses'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='rpgEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t('Rich Presence (RPC) & Status Activity')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Show dynamic Rich Presence (RPC) and status activity on Discord.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              {form.watch('rpgEnabled') && (
                <div className='bg-muted/20 space-y-4 rounded-lg p-4'>
                  <div className='text-sm font-semibold'>
                    {t('Discord RPC (Rich Presence) Details')}
                  </div>
                  <div className='grid gap-4 sm:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='rpcAppId'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>
                            {t('Application ID (Client ID)')}
                          </FormLabel>
                          <FormControl>
                            <Input
                              placeholder='123456789012345678'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t('Discord Developer Portal Application ID')}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='rpcDetails'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>
                            {t('Rich Presence Details (Title)')}
                          </FormLabel>
                          <FormControl>
                            <Input
                              placeholder='AI Router & Hub'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t('RPC top headline text (e.g. AI Service)')}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='rpcState'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>
                            {t('Rich Presence State (Subtitle)')}
                          </FormLabel>
                          <FormControl>
                            <Input
                              placeholder='Online & ready'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t('RPC bottom status line (e.g. Responding)')}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='rpcLargeImage'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Large Image Key')}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder='logo_large'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Rich Presence large asset key from Developer Portal'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='rpcLargeText'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Large Image Text')}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder='AI Service'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Tooltip text displayed when hovering over large image'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='rpcSmallImage'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('Small Image Key')}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder='status_online'
                              {...field}
                              value={field.value ?? ''}
                            />
                          </FormControl>
                          <FormDescription>
                            {t(
                              'Rich Presence small asset key from Developer Portal'
                            )}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                </div>
              )}

              <FormField
                control={form.control}
                name='onlyLinkedAccounts'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t('Only allow linked accounts to use AI features')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'When enabled, only linked site accounts can use AI features and their own balance is charged; no manual API key and no server environment key are required. When disabled, anyone can use the bot through the shared bot identity and linked accounts are not charged.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              <FormField
                control={form.control}
                name='dmEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t('Allow using the bot in Direct Messages')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Let users chat with the bot in DMs. Use the DM role whitelist below to restrict it to specific roles.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />

              <div className='space-y-4'>
                <h3 className='text-base font-semibold'>
                  {t('Role Permissions')}
                </h3>
                <div className='grid gap-4 sm:grid-cols-2'>
                  <FormField
                    control={form.control}
                    name='chatRoleIds'
                    render={({ field }) => (
                      <DiscordRoleMultiField
                        label={t('Chat Allowed Roles')}
                        description={t(
                          'Only members with one of these roles can use chat. Leave empty to allow everyone.'
                        )}
                        value={field.value ?? ''}
                        options={roleOptions}
                        {...roleState}
                        onChange={field.onChange}
                      />
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='imageRoleIds'
                    render={({ field }) => (
                      <DiscordRoleMultiField
                        label={t('Image Allowed Roles')}
                        description={t(
                          'Only members with one of these roles can generate images. Leave empty to allow everyone.'
                        )}
                        value={field.value ?? ''}
                        options={roleOptions}
                        {...roleState}
                        onChange={field.onChange}
                      />
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='videoRoleIds'
                    render={({ field }) => (
                      <DiscordRoleMultiField
                        label={t('Video Allowed Roles')}
                        description={t(
                          'Only members with one of these roles can generate videos. Leave empty to allow everyone.'
                        )}
                        value={field.value ?? ''}
                        options={roleOptions}
                        {...roleState}
                        onChange={field.onChange}
                      />
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='dmRoleIds'
                    render={({ field }) => (
                      <DiscordRoleMultiField
                        label={t('DM Allowed Roles')}
                        description={t(
                          'Only members with one of these roles can use the bot in DMs. Leave empty to allow everyone.'
                        )}
                        value={field.value ?? ''}
                        options={roleOptions}
                        {...roleState}
                        onChange={field.onChange}
                      />
                    )}
                  />
                </div>
              </div>
            </>
          )}

          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={isSubmitting || updateOption.isPending}
            isSaveDisabled={!oauthEnabled || !isDirty}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
