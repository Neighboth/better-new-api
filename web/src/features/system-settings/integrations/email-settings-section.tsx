import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { Eye, RotateCcw, FileText } from 'lucide-react'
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
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'

const emailTemplateTypes = [
  'verification',
  'password_reset',
  'system_error',
  'quota_warning',
  'ticket_created',
  'ticket_replied',
  'channel_disabled',
  'video_expiry',
  'fine_tuning_expiry',
  'user_banned',
  'user_suspended',
  'user_warning',
] as const

const emailLocaleKeys = [
  'tr',
  'en',
  'zh_CN',
  'zh_TW',
  'fr',
  'ru',
  'ja',
  'vi',
] as const
const emailTemplateOptionFields = Object.fromEntries(
  emailTemplateTypes.flatMap((type) =>
    emailLocaleKeys.flatMap((lang) => [
      [`EmailSubject_${type}_${lang}`, z.string().optional()],
      [`EmailBody_${type}_${lang}`, z.string().optional()],
    ])
  )
)

const createEmailSchema = (t: (key: string) => string) =>
  z.object({
    SMTPServer: z.string(),
    SMTPPort: z.string().refine((value) => {
      const trimmed = value.trim()
      if (!trimmed) return true
      return /^\d+$/.test(trimmed)
    }, t('Port must be a positive integer')),
    SMTPAccount: z.string(),
    SMTPFrom: z.string().refine((value) => {
      const trimmed = value.trim()
      if (!trimmed) return true
      return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmed)
    }, t('Enter a valid email or leave blank')),
    SMTPToken: z.string(),
    SMTPSSLEnabled: z.boolean(),
    SMTPStartTLSEnabled: z.boolean(),
    SMTPInsecureSkipVerify: z.boolean(),
    SMTPForceAuthLogin: z.boolean(),
    ...emailTemplateOptionFields,
  })

type EmailFormValues = z.infer<ReturnType<typeof createEmailSchema>>

type EmailSettingsSectionProps = {
  defaultValues: EmailFormValues
}

type SmtpSecurityMode = 'none' | 'ssl_tls' | 'starttls'

function getSmtpSecurityMode(values: {
  SMTPSSLEnabled: boolean
  SMTPStartTLSEnabled: boolean
}): SmtpSecurityMode {
  if (values.SMTPSSLEnabled) return 'ssl_tls'
  if (values.SMTPStartTLSEnabled) return 'starttls'
  return 'none'
}

export function EmailSettingsSection({
  defaultValues,
}: EmailSettingsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const emailSchema = createEmailSchema(t)

  const [testEmail, setTestEmail] = useState('')
  const [isSendingTest, setIsSendingTest] = useState(false)
  const [previewModal, setPreviewModal] = useState<{
    title: string
    subject: string
    html: string
  } | null>(null)

  const emailLangs = [
    { key: 'tr', label: 'Türkçe', flag: '🇹🇷' },
    { key: 'en', label: 'English', flag: '🇬🇧' },
    { key: 'zh_CN', label: '简体中文', flag: '🇨🇳' },
    { key: 'zh_TW', label: '繁體中文', flag: '🇹🇼' },
    { key: 'fr', label: 'Français', flag: '🇫🇷' },
    { key: 'ru', label: 'Русский', flag: '🇷🇺' },
    { key: 'ja', label: '日本語', flag: '🇯🇵' },
    { key: 'vi', label: 'Tiếng Việt', flag: '🇻🇳' },
  ] as const

  const { data: defaultTemplatesData } = useQuery({
    queryKey: ['email-default-templates'],
    queryFn: async () => {
      const res = await api.get('/api/option/email_default_templates')
      return res.data?.data as
        | Record<string, Record<string, { Subject: string; Body: string }>>
        | undefined
    },
    staleTime: 60000,
  })

  const renderPreviewHtml = (
    rawBody: string | undefined,
    langKey: string,
    type: string
  ) => {
    let body = rawBody || ''
    if (!body.trim()) {
      body =
        defaultTemplatesData?.[langKey]?.[type]?.Body ||
        defaultTemplatesData?.['en']?.[type]?.Body ||
        ''
    }
    return body
      .replaceAll('{{system_name}}', 'New API')
      .replaceAll('{{code}}', '849201')
      .replaceAll('{{email}}', 'user@example.com')
      .replaceAll('{{year}}', new Date().getFullYear().toString())
      .replaceAll('{{valid_minutes}}', '10')
      .replaceAll('{{reset_url}}', 'https://example.com/reset-password')
      .replaceAll(
        '{{link}}',
        type === 'verification'
          ? 'https://example.com/verify-code?code=849201'
          : 'https://example.com/reset-password'
      )
      .replaceAll('{{username}}', 'alex')
      .replaceAll('{{model}}', 'Qwen/Qwen2.5-7B-Instruct')
      .replaceAll('{{job_id}}', 'ftjob-1234567890')
      .replaceAll('{{file_name}}', 'promo-render-4k.mp4')
      .replaceAll('{{video_url}}', 'https://example.com/uploads/videos/1/promo-render-4k.mp4')
      .replaceAll('{{days_left}}', '3')
      .replaceAll('{{expires_at}}', '2026-12-31')
      .replaceAll('{{download_url}}', 'https://example.com/custom-models')
  }

  const renderPreviewSubject = (
    rawSubject: string | undefined,
    langKey: string,
    type: string
  ) => {
    let subject =
      rawSubject ||
      defaultTemplatesData?.[langKey]?.[type]?.Subject ||
      defaultTemplatesData?.['en']?.[type]?.Subject ||
      ''
    return subject
      .replaceAll('{{system_name}}', 'New API')
      .replaceAll('{{code}}', '849201')
      .replaceAll('{{email}}', 'user@example.com')
      .replaceAll('{{year}}', new Date().getFullYear().toString())
      .replaceAll('{{valid_minutes}}', '10')
      .replaceAll('{{ticket_id}}', '42')
      .replaceAll('{{ticket_title}}', 'Example support request')
      .replaceAll('{{channel_id}}', '7')
      .replaceAll('{{channel_name}}', 'Example channel')
      .replaceAll('{{username}}', 'alex')
      .replaceAll('{{model}}', 'Qwen/Qwen2.5-7B-Instruct')
      .replaceAll('{{job_id}}', 'ftjob-1234567890')
      .replaceAll('{{days_left}}', '3')
      .replaceAll('{{expires_at}}', '2026-12-31 23:59 UTC')
  }

  const form = useForm<EmailFormValues>({
    resolver: zodResolver(emailSchema),
    defaultValues,
  })

  useResetForm(form, defaultValues)

  const handleSendTestEmail = async () => {
    if (!testEmail || !testEmail.includes('@')) {
      toast.error(t('Please enter a valid email address'))
      return
    }
    setIsSendingTest(true)
    try {
      const res = await api.post('/api/option/test_email', { email: testEmail })
      if (res.data?.success) {
        toast.success(
          t(
            'Test email sent successfully! Please check your inbox and spam folder.'
          )
        )
      } else {
        toast.error(res.data?.message || t('Failed to send test email'))
      }
    } catch (err: any) {
      toast.error(
        err.response?.data?.message ||
          err.message ||
          t('Failed to send test email')
      )
    } finally {
      setIsSendingTest(false)
    }
  }

  const onSubmit = async (values: EmailFormValues) => {
    const securityMode = getSmtpSecurityMode(values)
    const sanitized = {
      SMTPServer: values.SMTPServer.trim(),
      SMTPPort: values.SMTPPort.trim(),
      SMTPAccount: values.SMTPAccount.trim(),
      SMTPFrom: values.SMTPFrom.trim(),
      SMTPToken: values.SMTPToken.trim(),
      SMTPSSLEnabled: securityMode === 'ssl_tls',
      SMTPStartTLSEnabled: securityMode === 'starttls',
      SMTPInsecureSkipVerify: values.SMTPInsecureSkipVerify,
      SMTPForceAuthLogin: values.SMTPForceAuthLogin,
    }

    const initial = {
      SMTPServer: defaultValues.SMTPServer.trim(),
      SMTPPort: defaultValues.SMTPPort.trim(),
      SMTPAccount: defaultValues.SMTPAccount.trim(),
      SMTPFrom: defaultValues.SMTPFrom.trim(),
      SMTPToken: defaultValues.SMTPToken.trim(),
      SMTPSSLEnabled: defaultValues.SMTPSSLEnabled,
      SMTPStartTLSEnabled: defaultValues.SMTPStartTLSEnabled,
      SMTPInsecureSkipVerify: defaultValues.SMTPInsecureSkipVerify,
      SMTPForceAuthLogin: defaultValues.SMTPForceAuthLogin,
    }

    const updates: Array<{ key: string; value: string | boolean }> = []

    if (sanitized.SMTPServer !== initial.SMTPServer) {
      updates.push({ key: 'SMTPServer', value: sanitized.SMTPServer })
    }

    if (sanitized.SMTPPort !== initial.SMTPPort) {
      updates.push({ key: 'SMTPPort', value: sanitized.SMTPPort })
    }

    if (sanitized.SMTPAccount !== initial.SMTPAccount) {
      updates.push({ key: 'SMTPAccount', value: sanitized.SMTPAccount })
    }

    if (sanitized.SMTPFrom !== initial.SMTPFrom) {
      updates.push({ key: 'SMTPFrom', value: sanitized.SMTPFrom })
    }

    if (sanitized.SMTPToken && sanitized.SMTPToken !== initial.SMTPToken) {
      updates.push({ key: 'SMTPToken', value: sanitized.SMTPToken })
    }

    if (sanitized.SMTPSSLEnabled !== initial.SMTPSSLEnabled) {
      updates.push({
        key: 'SMTPSSLEnabled',
        value: sanitized.SMTPSSLEnabled,
      })
    }

    if (sanitized.SMTPStartTLSEnabled !== initial.SMTPStartTLSEnabled) {
      updates.push({
        key: 'SMTPStartTLSEnabled',
        value: sanitized.SMTPStartTLSEnabled,
      })
    }

    if (sanitized.SMTPInsecureSkipVerify !== initial.SMTPInsecureSkipVerify) {
      updates.push({
        key: 'SMTPInsecureSkipVerify',
        value: sanitized.SMTPInsecureSkipVerify,
      })
    }

    if (sanitized.SMTPForceAuthLogin !== initial.SMTPForceAuthLogin) {
      updates.push({
        key: 'SMTPForceAuthLogin',
        value: sanitized.SMTPForceAuthLogin,
      })
    }

    for (const lang of emailLangs) {
      for (const tType of emailTemplateTypes) {
        const subjKey =
          `EmailSubject_${tType}_${lang.key}` as keyof EmailFormValues
        const bodyKey =
          `EmailBody_${tType}_${lang.key}` as keyof EmailFormValues
        const subjVal = values[subjKey] ?? ''
        const initSubj = defaultValues[subjKey] ?? ''
        if (subjVal !== initSubj) {
          updates.push({ key: subjKey, value: subjVal })
        }

        const bodyVal = values[bodyKey] ?? ''
        const initBody = defaultValues[bodyKey] ?? ''
        if (bodyVal !== initBody) {
          updates.push({ key: bodyKey, value: bodyVal })
        }
      }
    }

    for (const update of updates) {
      await updateOption.mutateAsync(update)
    }
  }

  return (
    <SettingsSection title={t('SMTP Email')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)} autoComplete='off'>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save SMTP settings'
          />
          <FormField
            control={form.control}
            name='SMTPServer'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('SMTP Host')}</FormLabel>
                <FormControl>
                  <Input
                    autoComplete='off'
                    placeholder={t('smtp.example.com')}
                    {...field}
                    onChange={(event) => field.onChange(event.target.value)}
                  />
                </FormControl>
                <FormDescription>
                  {t('Hostname or IP of your SMTP provider')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='grid gap-6 md:grid-cols-2'>
            <FormField
              control={form.control}
              name='SMTPPort'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Port')}</FormLabel>
                  <FormControl>
                    <Input
                      autoComplete='off'
                      type='number'
                      placeholder='587'
                      {...field}
                      onChange={(event) => field.onChange(event.target.value)}
                    />
                  </FormControl>
                  <FormDescription>
                    {t('Common ports include 25, 465, and 587')}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormItem>
              <FormLabel>{t('SMTP encryption')}</FormLabel>
              <FormControl>
                <RadioGroup
                  value={getSmtpSecurityMode({
                    SMTPSSLEnabled: form.watch('SMTPSSLEnabled'),
                    SMTPStartTLSEnabled: form.watch('SMTPStartTLSEnabled'),
                  })}
                  onValueChange={(value) => {
                    const mode = value as SmtpSecurityMode
                    form.setValue('SMTPSSLEnabled', mode === 'ssl_tls', {
                      shouldDirty: true,
                    })
                    form.setValue('SMTPStartTLSEnabled', mode === 'starttls', {
                      shouldDirty: true,
                    })
                  }}
                  className='gap-3'
                >
                  <div className='flex items-center gap-2'>
                    <RadioGroupItem value='none' id='smtp-security-none' />
                    <Label
                      htmlFor='smtp-security-none'
                      className='cursor-pointer font-normal'
                    >
                      {t('No encryption')}
                    </Label>
                  </div>
                  <div className='flex items-center gap-2'>
                    <RadioGroupItem
                      value='ssl_tls'
                      id='smtp-security-ssl-tls'
                    />
                    <Label
                      htmlFor='smtp-security-ssl-tls'
                      className='cursor-pointer font-normal'
                    >
                      {t('SSL/TLS')}
                    </Label>
                  </div>
                  <div className='flex items-center gap-2'>
                    <RadioGroupItem
                      value='starttls'
                      id='smtp-security-starttls'
                    />
                    <Label
                      htmlFor='smtp-security-starttls'
                      className='cursor-pointer font-normal'
                    >
                      {t('STARTTLS')}
                    </Label>
                  </div>
                </RadioGroup>
              </FormControl>
              <FormDescription>
                {t('Choose one SMTP transport security mode')}
              </FormDescription>
            </FormItem>

            <FormField
              control={form.control}
              name='SMTPInsecureSkipVerify'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>
                      {t('Skip SMTP TLS certificate verification')}
                    </FormLabel>
                    <FormDescription>
                      {t(
                        'Allow self-signed or hostname-mismatched SMTP certificates'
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
              name='SMTPForceAuthLogin'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Force AUTH LOGIN')}</FormLabel>
                    <FormDescription>
                      {t('Force SMTP authentication using AUTH LOGIN method')}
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
          </div>
          <FormField
            control={form.control}
            name='SMTPAccount'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Username')}</FormLabel>
                <FormControl>
                  <Input
                    autoComplete='off'
                    placeholder={t('noreply@example.com')}
                    {...field}
                    onChange={(event) => field.onChange(event.target.value)}
                  />
                </FormControl>
                <FormDescription>
                  {t('Account used when authenticating with the SMTP server')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='SMTPFrom'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('From Address')}</FormLabel>
                <FormControl>
                  <Input
                    autoComplete='off'
                    placeholder={t('New API <noreply@example.com>')}
                    {...field}
                    onChange={(event) => field.onChange(event.target.value)}
                  />
                </FormControl>
                <FormDescription>
                  {t('Display name and email used in outgoing messages')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='SMTPToken'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Password / Access Token')}</FormLabel>
                <FormControl>
                  <Input
                    autoComplete='off'
                    type='password'
                    placeholder={t('Enter new token to update')}
                    {...field}
                    onChange={(event) => field.onChange(event.target.value)}
                  />
                </FormControl>
                <FormDescription>
                  {t('Leave blank to keep the existing credential')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          {/* Test Email Section */}
          <div className='bg-muted/20 mt-4 space-y-3 rounded-lg border p-4'>
            <div className='text-sm font-medium'>
              {t('Test SMTP Configuration')}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Send a test verification email to confirm your SMTP configuration is working properly.'
              )}
            </p>
            <div className='flex max-w-md gap-2'>
              <Input
                type='email'
                placeholder={t('test@example.com')}
                value={testEmail}
                onChange={(e) => setTestEmail(e.target.value)}
              />
              <Button
                type='button'
                variant='outline'
                disabled={isSendingTest}
                onClick={handleSendTestEmail}
              >
                {isSendingTest ? t('Sending...') : t('Send Test Email')}
              </Button>
            </div>
          </div>
          {/* Multilingual Email Templates Section */}
          <div className='mt-6 space-y-4 border-t pt-6'>
            <div>
              <h3 className='text-base font-semibold'>
                {t('Email Templates')}
              </h3>
              <p className='text-muted-foreground mt-1 text-xs'>
                {t(
                  'Customize responsive HTML emails. If left blank, modern responsive built-in templates will be used.'
                )}
              </p>
            </div>

            <Tabs defaultValue='verification' className='w-full'>
              <TabsList className='mb-4 flex !h-auto w-full flex-wrap justify-start gap-1 p-1'>
                {emailTemplateTypes.map((type) => (
                  <TabsTrigger
                    key={type}
                    value={type}
                    className='flex-none px-2.5 py-1.5 text-xs'
                  >
                    {t(
                      {
                        verification: 'Verification Code Email',
                        password_reset: 'Password Reset Email',
                        system_error: 'System Error Alert',
                        quota_warning: 'Quota Warning',
                        ticket_created: 'New Ticket Notification',
                        ticket_replied: 'Ticket Reply Notification',
                        channel_disabled: 'Channel Disabled Alert',
                        video_expiry: 'Video Expiry Reminder',
                        fine_tuning_expiry: 'Fine-Tuning Expiry Reminder',
                        user_banned: 'Account Banned Notice',
                        user_suspended: 'Account Suspended Notice',
                        user_warning: 'Account Warning Notice',
                      }[type]
                    )}
                  </TabsTrigger>
                ))}
              </TabsList>

              {emailTemplateTypes.map((type) => (
                <TabsContent key={type} value={type} className='space-y-4'>
                  <Tabs defaultValue='tr' className='w-full'>
                    <TabsList className='mb-4 grid h-auto w-full grid-cols-4 gap-1 p-1 sm:grid-cols-8'>
                      {emailLangs.map((lang) => (
                        <TabsTrigger
                          key={lang.key}
                          value={lang.key}
                          className='flex items-center justify-center gap-1.5 px-2 py-1.5 text-xs'
                        >
                          <span>{lang.flag}</span>
                          <span className='truncate'>{lang.label}</span>
                        </TabsTrigger>
                      ))}
                    </TabsList>

                    {emailLangs.map((lang) => {
                      const subjKey =
                        `EmailSubject_${type}_${lang.key}` as keyof EmailFormValues
                      const bodyKey =
                        `EmailBody_${type}_${lang.key}` as keyof EmailFormValues
                      const currentSubject = form.watch(subjKey) as
                        | string
                        | undefined
                      const currentBody = form.watch(bodyKey) as
                        | string
                        | undefined
                      const defaultTemplate =
                        defaultTemplatesData?.[lang.key]?.[type] ||
                        defaultTemplatesData?.['en']?.[type]
                      const defaultSubj = defaultTemplate?.Subject || ''
                      const defaultBody = defaultTemplate?.Body || ''
                      const templateVariables: Record<string, string[]> = {
                        verification: [
                          'system_name',
                          'year',
                          'valid_minutes',
                          'link',
                        ],
                        password_reset: [
                          'system_name',
                          'year',
                          'valid_minutes',
                          'link',
                        ],
                        system_error: [
                          'system_name',
                          'year',
                          'error_message',
                          'time',
                        ],
                        quota_warning: [
                          'system_name',
                          'year',
                          'user_name',
                          'quota_remaining',
                          'topup_link',
                        ],
                        ticket_created: [
                          'system_name',
                          'year',
                          'ticket_id',
                          'ticket_title',
                          'user_name',
                          'user_email',
                          'category',
                          'priority',
                          'message',
                        ],
                        ticket_replied: [
                          'system_name',
                          'year',
                          'ticket_id',
                          'ticket_title',
                          'reply_message',
                          'dashboard_link',
                        ],
                        channel_disabled: [
                          'system_name',
                          'year',
                          'channel_id',
                          'channel_name',
                          'reason',
                          'time',
                        ],
                        video_expiry: [
                          'system_name',
                          'year',
                          'username',
                          'file_name',
                          'days_left',
                          'expires_at',
                          'video_url',
                        ],
                        fine_tuning_expiry: [
                          'system_name',
                          'year',
                          'username',
                          'model',
                          'job_id',
                          'days_left',
                          'expires_at',
                          'download_url',
                        ],
                        user_banned: [
                          'system_name',
                          'year',
                          'username',
                          'reason',
                          'until',
                          'support_url',
                        ],
                        user_suspended: [
                          'system_name',
                          'year',
                          'username',
                          'reason',
                          'until',
                          'support_url',
                        ],
                        user_warning: [
                          'system_name',
                          'year',
                          'username',
                          'reason',
                          'warning_count',
                          'support_url',
                        ],
                      }
                      const variables = templateVariables[type] || [
                        'system_name',
                        'year',
                      ]

                      return (
                        <TabsContent
                          key={lang.key}
                          value={lang.key}
                          className='space-y-4'
                        >
                          <div className='text-muted-foreground bg-muted/40 rounded-md p-3 text-xs'>
                            <span className='font-semibold'>
                              {t('Available Variables:')}
                            </span>{' '}
                            {variables.map((variable, index) => (
                              <span key={variable}>
                                {index > 0 ? ', ' : ''}
                                <code className='bg-background rounded px-1 py-0.5'>{`{{${variable}}}`}</code>
                              </span>
                            ))}
                          </div>
                          <div className='bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded-md border p-2.5'>
                            <span className='flex items-center gap-1.5 text-xs font-medium'>
                              <span>{lang.flag}</span>
                              <span>
                                {lang.label} {t('Template')}
                              </span>
                              {!currentBody?.trim() &&
                              !currentSubject?.trim() ? (
                                <span className='bg-primary/10 text-primary rounded px-1.5 py-0.5 text-[10px] font-normal'>
                                  {t('Default Built-in')}
                                </span>
                              ) : (
                                <span className='rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] font-normal text-amber-600 dark:text-amber-400'>
                                  {t('Customized')}
                                </span>
                              )}
                            </span>
                            <div className='flex items-center gap-1.5'>
                              <Button
                                type='button'
                                variant='outline'
                                size='sm'
                                className='h-7 gap-1 text-xs'
                                onClick={() => {
                                  if (defaultSubj) {
                                    form.setValue(subjKey, defaultSubj, {
                                      shouldDirty: true,
                                    })
                                  }
                                  if (defaultBody) {
                                    form.setValue(bodyKey, defaultBody, {
                                      shouldDirty: true,
                                    })
                                  }
                                  toast.success(
                                    t('Loaded default template into editor')
                                  )
                                }}
                              >
                                <FileText className='h-3.5 w-3.5' />
                                {t('Load Default')}
                              </Button>
                              <Button
                                type='button'
                                variant='outline'
                                size='sm'
                                className='text-muted-foreground hover:text-destructive h-7 gap-1 text-xs'
                                onClick={() => {
                                  form.setValue(subjKey, '', {
                                    shouldDirty: true,
                                  })
                                  form.setValue(bodyKey, '', {
                                    shouldDirty: true,
                                  })
                                  toast.success(t('Reset to default template'))
                                }}
                              >
                                <RotateCcw className='h-3.5 w-3.5' />
                                {t('Reset')}
                              </Button>
                              <Button
                                type='button'
                                variant='secondary'
                                size='sm'
                                className='h-7 gap-1 text-xs'
                                onClick={() => {
                                  setPreviewModal({
                                    title: `${t('Preview')}: ${lang.label} - ${t({ verification: 'Verification Code Email', password_reset: 'Password Reset Email', system_error: 'System Error Alert', quota_warning: 'Quota Warning', ticket_created: 'New Ticket Notification', ticket_replied: 'Ticket Reply Notification', channel_disabled: 'Channel Disabled Alert', video_expiry: 'Video Expiry Reminder', fine_tuning_expiry: 'Fine-Tuning Expiry Reminder', user_banned: 'Account Banned Notice', user_suspended: 'Account Suspended Notice', user_warning: 'Account Warning Notice' }[type])}`,
                                    subject: renderPreviewSubject(
                                      currentSubject,
                                      lang.key,
                                      type
                                    ),
                                    html: renderPreviewHtml(
                                      currentBody,
                                      lang.key,
                                      type
                                    ),
                                  })
                                }}
                              >
                                <Eye className='h-3.5 w-3.5' />
                                {t('Preview')}
                              </Button>
                            </div>
                          </div>

                          <FormField
                            control={form.control}
                            name={subjKey as any}
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>
                                  {t('Subject')} ({lang.label})
                                </FormLabel>
                                <FormControl>
                                  <Input
                                    placeholder={
                                      defaultSubj ||
                                      t('Leave blank to use default subject')
                                    }
                                    {...field}
                                    value={field.value ?? ''}
                                  />
                                </FormControl>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                          <FormField
                            control={form.control}
                            name={bodyKey as any}
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>
                                  {t('HTML Content')} ({lang.label})
                                </FormLabel>
                                <FormControl>
                                  <Textarea
                                    rows={8}
                                    placeholder={t(
                                      'Leave blank to use default modern responsive HTML template'
                                    )}
                                    {...field}
                                    value={field.value ?? ''}
                                  />
                                </FormControl>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                        </TabsContent>
                      )
                    })}
                  </Tabs>
                </TabsContent>
              ))}
            </Tabs>
          </div>{' '}
        </SettingsForm>
      </Form>

      {previewModal && (
        <Dialog
          open={Boolean(previewModal)}
          onOpenChange={(open) => !open && setPreviewModal(null)}
        >
          <DialogContent className='flex max-h-[85vh] max-w-3xl flex-col p-6'>
            <DialogHeader>
              <DialogTitle>{previewModal.title}</DialogTitle>
            </DialogHeader>
            <div className='mt-2 border-b pb-2 text-sm font-medium break-all'>
              {t('Subject')}:{' '}
              <span className='text-muted-foreground font-normal'>
                {previewModal.subject}
              </span>
            </div>
            <div className='mt-2 flex-1 overflow-hidden rounded-md border bg-white'>
              <iframe
                title='Email Preview'
                className='h-[550px] w-full border-0'
                srcDoc={previewModal.html}
                sandbox=''
              />
            </div>
          </DialogContent>
        </Dialog>
      )}
    </SettingsSection>
  )
}
