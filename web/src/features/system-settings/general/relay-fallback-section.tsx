import { useQuery } from '@tanstack/react-query'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import { MultiSelect } from '@/components/multi-select'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { getAllChannels } from '@/features/channels/api'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import { parseSettingList } from '../lib/setting-lists'

const fallbackSchema = z.object({
  enable_fallback: z.boolean(),
  fallback_models: z.string(),
  fallback_chat_models: z.string().optional().default(''),
  fallback_image_models: z.string().optional().default(''),
  fallback_tts_models: z.string().optional().default(''),
  fallback_stt_models: z.string().optional().default(''),
  fallback_video_models: z.string().optional().default(''),
  fallback_system_prompt: z.string(),
  fallback_excluded_channels: z.string().optional().default(''),
  first_token_timeout_seconds: z.coerce.number().int().min(0).max(3600),
})

type FallbackFormValues = z.infer<typeof fallbackSchema>

type RelayFallbackSectionProps = {
  defaultValues: FallbackFormValues
}

export function RelayFallbackSection({
  defaultValues,
}: RelayFallbackSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const { modelOptions, modelEmptyText } = useSiteModelOptions()
  const channelsQuery = useQuery({
    queryKey: ['relay-fallback-channels'],
    queryFn: getAllChannels,
  })
  const channelOptions = (channelsQuery.data?.data?.items ?? []).map(
    (channel) => ({
      value: String(channel.id),
      label: `${channel.name} (#${channel.id})`,
    })
  )
  let channelEmptyText = t('No channels available')
  if (channelsQuery.isPending) {
    channelEmptyText = t('Loading...')
  } else if (channelsQuery.isError) {
    channelEmptyText = t('Failed to load channels')
  }

  const form = useForm({
    resolver: zodResolver(fallbackSchema),
    defaultValues,
  })

  useResetForm(form, defaultValues)

  const onSubmit = async (data: FallbackFormValues) => {
    const keyMap: Record<keyof FallbackFormValues, string> = {
      enable_fallback: 'relay_fallback_setting.enable_fallback',
      fallback_models: 'relay_fallback_setting.fallback_models',
      fallback_chat_models: 'relay_fallback_setting.fallback_chat_models',
      fallback_image_models: 'relay_fallback_setting.fallback_image_models',
      fallback_tts_models: 'relay_fallback_setting.fallback_tts_models',
      fallback_stt_models: 'relay_fallback_setting.fallback_stt_models',
      fallback_video_models: 'relay_fallback_setting.fallback_video_models',
      fallback_system_prompt: 'relay_fallback_setting.fallback_system_prompt',
      fallback_excluded_channels:
        'relay_fallback_setting.fallback_excluded_channels',
      first_token_timeout_seconds:
        'relay_fallback_setting.first_token_timeout_seconds',
    }

    const updates = Object.entries(data).filter(
      ([key, value]) => value !== defaultValues[key as keyof FallbackFormValues]
    )

    for (const [key, value] of updates) {
      const optionKey = keyMap[key as keyof FallbackFormValues]
      await updateOption.mutateAsync({ key: optionKey, value })
    }
  }

  return (
    <SettingsSection title={t('Relay Fallback')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />
          <FormField
            control={form.control}
            name='enable_fallback'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable Relay Fallback')}</FormLabel>
                  <FormDescription>
                    {t(
                      'When the requested model fails or has no price configured, try the fallback models below.'
                    )}
                  </FormDescription>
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
            name='fallback_chat_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Chat Fallback Models')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('Chat Fallback Models')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Fallback models for chat and text completions. If left blank, general fallback models will be used.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_image_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Image Fallback Models')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('Image Fallback Models')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Separate fallback models for image generation requests so image models do not fall back to chat models.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_tts_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('TTS (Speech) Fallback Models')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('TTS (Speech) Fallback Models')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t('Fallback models for text-to-speech requests.')}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_stt_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('STT (Audio Transcription) Fallback Models')}
                </FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('STT (Audio Transcription) Fallback Models')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Fallback models for audio transcription and translation requests.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_video_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Video Fallback Models')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('Video Fallback Models')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t('Fallback models for video generation requests.')}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_excluded_channels'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('Channels excluded from relay fallback')}
                </FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('Channels excluded from relay fallback')}
                    allowCreate
                    emptyText={channelEmptyText}
                    options={channelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select channels...')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Selected channels are skipped only during relay fallback. A direct request to their model still uses them.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('General Fallback Models (Legacy)')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    aria-label={t('General Fallback Models (Legacy)')}
                    allowCreate
                    emptyText={modelEmptyText}
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join(','))}
                    placeholder={t('Select items...')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Global fallback models used as default for text chat when specific chat fallback is unset.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='fallback_system_prompt'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Fallback System Prompt')}</FormLabel>
                <FormControl>
                  <Textarea
                    {...field}
                    rows={4}
                    placeholder={t(
                      'Optional system prompt applied to every relay attempt'
                    )}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Prepended to system message. You can use variables ${modelid} and ${modelname} which will be automatically replaced with the requested model ID and display name.',
                    'Sistem mesajının önüne eklenir. İstenen model kimliği için ${modelid}, modelin görünen adı için ${modelname} değişkenlerini kullanabilirsiniz.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='first_token_timeout_seconds'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('First Token Timeout (Seconds)')}</FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    type='number'
                    min={0}
                    max={3600}
                    step={1}
                    value={
                      typeof field.value === 'number' ||
                      typeof field.value === 'string'
                        ? field.value
                        : 0
                    }
                    onChange={(event) =>
                      field.onChange(
                        event.target.value === ''
                          ? 0
                          : Number(event.target.value)
                      )
                    }
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Stops a streaming attempt when no token arrives within this many seconds. Set 0 to disable the timer for long reasoning models.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
