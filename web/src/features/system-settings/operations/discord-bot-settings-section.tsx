import { zodResolver } from '@hookform/resolvers/zod'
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

import {
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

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
      language: defaultValues.language ?? 'en',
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
    },
  })

  const { isDirty, isSubmitting } = form.formState
  const botEnabled = oauthEnabled && form.watch('enabled')
  const { modelOptions, modelEmptyText } = useSiteModelOptions(botEnabled)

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
                        value={field.value ?? 'en'}
                        onValueChange={field.onChange}
                      >
                        <FormControl>
                          <SelectTrigger>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value='tr'>Türkçe (tr)</SelectItem>
                          <SelectItem value='en'>English (en)</SelectItem>
                          <SelectItem value='zh_CN'>
                            简体中文 (zh-CN)
                          </SelectItem>
                          <SelectItem value='zh_TW'>
                            繁體中文 (zh-TW)
                          </SelectItem>
                          <SelectItem value='ja'>日本語 (ja)</SelectItem>
                          <SelectItem value='ko'>한국어 (ko)</SelectItem>
                          <SelectItem value='de'>Deutsch (de)</SelectItem>
                          <SelectItem value='fr'>Français (fr)</SelectItem>
                          <SelectItem value='es'>Español (es)</SelectItem>
                          <SelectItem value='ru'>Русский (ru)</SelectItem>
                          <SelectItem value='vi'>Tiếng Việt (vi)</SelectItem>
                          <SelectItem value='ar'>العربية (ar)</SelectItem>
                          <SelectItem value='pt'>Português (pt)</SelectItem>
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
                  name='autoReplyChannelId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Auto-Reply Channel ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='123456789012345678'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Specific Discord Channel ID where the bot automatically replies to all incoming messages'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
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
                    <FormItem>
                      <FormLabel>{t('Chat Channel ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='123456789012345678'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'Channel where normal messages receive AI chat replies'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='imageChannelId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Image Channel ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='123456789012345678'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Channel where image commands are accepted')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='videoChannelId'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Video Channel ID')}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='123456789012345678'
                          {...field}
                          value={field.value ?? ''}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Channel where video commands are accepted')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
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
                        checked={field.value}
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
                          'When enabled, Discord users without a linked site account can never use the bot’s AI chat, image or video features. Linked accounts are charged directly from their own balance; no manual API key and no server environment key are required.'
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
