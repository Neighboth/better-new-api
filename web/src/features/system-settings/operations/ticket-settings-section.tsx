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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { useForm, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'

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
  liveSupportEnabled: z.boolean(),
  notifyAdminOnNewTicket: z.boolean(),
  notifyUserOnReply: z.boolean(),
  aiAssistantEnabled: z.boolean(),
  aiAssistantModel: z.string(),
  aiAssistantSystemPrompt: z.string(),
  mediaMaxGlobalGB: z.coerce.number().min(0),
  mediaMaxPerTicketMB: z.coerce.number().min(0),
  liveSupportMaxConcurrentPerIP: z.coerce.number().int().min(0),
  liveSupportDailyGuestLimit: z.coerce.number().int().min(0),
})

type Values = z.infer<typeof schema>

export function TicketSettingsSection({
  defaultValues,
}: {
  defaultValues: {
    enabled: boolean
    liveSupportEnabled: boolean
    notifyAdminOnNewTicket: boolean
    notifyUserOnReply: boolean
    aiAssistantEnabled?: boolean
    aiAssistantModel?: string
    aiAssistantSystemPrompt?: string
    mediaMaxGlobalGB?: number
    mediaMaxPerTicketMB?: number
    liveSupportMaxConcurrentPerIP?: number
    liveSupportDailyGuestLimit?: number
  }
}) {
  const { t } = useTranslation()
  const updateOptionsBulk = useUpdateOptionsBulk()

  const buildInitialValues = (): Values => ({
    enabled: defaultValues.enabled,
    liveSupportEnabled: defaultValues.liveSupportEnabled,
    notifyAdminOnNewTicket: defaultValues.notifyAdminOnNewTicket,
    notifyUserOnReply: defaultValues.notifyUserOnReply,
    aiAssistantEnabled: defaultValues.aiAssistantEnabled ?? true,
    aiAssistantModel: defaultValues.aiAssistantModel ?? 'gemini-1.5-flash',
    aiAssistantSystemPrompt:
      defaultValues.aiAssistantSystemPrompt ??
      'You are a helpful customer support agent for our API platform. Use markdown and BUTTON[Text](url) when directing users to external links.',
    mediaMaxGlobalGB: defaultValues.mediaMaxGlobalGB ?? 50,
    mediaMaxPerTicketMB: defaultValues.mediaMaxPerTicketMB ?? 500,
    liveSupportMaxConcurrentPerIP:
      defaultValues.liveSupportMaxConcurrentPerIP ?? 1,
    liveSupportDailyGuestLimit: defaultValues.liveSupportDailyGuestLimit ?? 10,
  })

  const form = useForm<Values>({
    resolver: zodResolver(schema) as unknown as Resolver<Values>,
    defaultValues: buildInitialValues(),
  })

  useEffect(() => {
    form.reset(buildInitialValues())
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    defaultValues.enabled,
    defaultValues.liveSupportEnabled,
    defaultValues.notifyAdminOnNewTicket,
    defaultValues.notifyUserOnReply,
    defaultValues.aiAssistantEnabled,
    defaultValues.aiAssistantModel,
    defaultValues.aiAssistantSystemPrompt,
    defaultValues.mediaMaxGlobalGB,
    defaultValues.mediaMaxPerTicketMB,
    defaultValues.liveSupportMaxConcurrentPerIP,
    defaultValues.liveSupportDailyGuestLimit,
  ])

  const onSubmit = async (values: Values) => {
    try {
      await updateOptionsBulk.mutateAsync({
        'ticket_setting.enabled': values.enabled,
        'ticket_setting.live_support_enabled': values.liveSupportEnabled,
        'ticket_setting.notify_admin_on_new_ticket':
          values.notifyAdminOnNewTicket,
        'ticket_setting.notify_user_on_reply': values.notifyUserOnReply,
        'ticket_setting.ai_assistant_enabled': values.aiAssistantEnabled,
        'ticket_setting.ai_assistant_model': values.aiAssistantModel,
        'ticket_setting.ai_assistant_system_prompt':
          values.aiAssistantSystemPrompt,
        'ticket_setting.media_max_global_gb': values.mediaMaxGlobalGB,
        'ticket_setting.media_max_per_ticket_mb': values.mediaMaxPerTicketMB,
        'ticket_setting.live_support_max_concurrent_per_ip':
          values.liveSupportMaxConcurrentPerIP,
        'ticket_setting.live_support_daily_guest_limit':
          values.liveSupportDailyGuestLimit,
      })

      form.reset(values)
      toast.success(t('Ticket and support settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  return (
    <SettingsSection title={t('Support & Tickets')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <FormField
            control={form.control}
            name='enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable Support Ticket System')}</FormLabel>
                  <FormDescription>
                    {t('Allow registered users to open and manage support tickets from their dashboard.')}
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
            name='liveSupportEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable Live Support System')}</FormLabel>
                  <FormDescription>
                    {t('Enable or disable the live support system across the floating widget, support tickets page, and API.')}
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
            name='notifyAdminOnNewTicket'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Notify Admin on New Ticket')}</FormLabel>
                  <FormDescription>
                    {t('Send an email notification to the system administrator whenever a new ticket is opened.')}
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
            name='notifyUserOnReply'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Notify User on Support Reply')}</FormLabel>
                  <FormDescription>
                    {t('Send an email notification to the user when support responds to their ticket.')}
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
            name='aiAssistantEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable AI Support Assistant')}</FormLabel>
                  <FormDescription>
                    {t('Automatically respond to live support and tickets using AI when no human agent is online.')}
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

          <SettingsFormGrid>
            <FormField
              control={form.control}
              name='aiAssistantModel'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('AI Assistant Model')}</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='gemini-1.5-flash'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Model used by the AI support assistant (e.g. gemini-1.5-flash, gpt-4o-mini).')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='mediaMaxGlobalGB'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Global Ticket Media Storage Limit (GB)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      step='0.5'
                      placeholder='50'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Maximum total disk space across all tickets (0 = unlimited). Files are removed automatically when a ticket is deleted.')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='mediaMaxPerTicketMB'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Per-Ticket Media Storage Limit (MB)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      step='10'
                      placeholder='500'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Maximum cumulative attachment size allowed per single ticket (0 = unlimited). Each message is capped at 100 MB.')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='liveSupportMaxConcurrentPerIP'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Max Concurrent Live Support per IP')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      step={1}
                      placeholder='1'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Maximum number of simultaneous active live support sessions allowed from the same IP address (0 = unlimited).')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='liveSupportDailyGuestLimit'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Daily Guest Live Support Limit (per IP)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      step={1}
                      placeholder='10'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Maximum number of live support sessions an unauthenticated visitor can open per day from the same IP address (0 = unlimited).')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </SettingsFormGrid>

          <FormField
            control={form.control}
            name='aiAssistantSystemPrompt'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('AI Assistant System Prompt')}</FormLabel>
                <FormControl>
                  <Textarea
                    placeholder='You are a helpful customer support agent...'
                    rows={4}
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  {t('Instructions for the AI assistant. Supports Markdown and clickable BUTTON[Text](url) syntax.')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOptionsBulk.isPending}
            isSaveDisabled={!form.formState.isDirty}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
