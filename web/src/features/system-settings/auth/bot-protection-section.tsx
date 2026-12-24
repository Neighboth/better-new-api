import { zodResolver } from '@hookform/resolvers/zod'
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
import { ArrowDown, ArrowUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { preloadMTCaptchaScript } from '@/components/captcha-widget'
import { Button } from '@/components/ui/button'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { CaptchaDialog } from '@/features/auth/components/captcha-dialog'
import type { CaptchaProviderOption } from '@/features/auth/hooks/use-captcha'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import {
  useUpdateOption,
  useUpdateOptionsBulk,
} from '../hooks/use-update-option'

const captchaProviders = [
  'turnstile',
  'recaptcha',
  'hcaptcha',
  'mtcaptcha',
  'altcha',
  'image',
] as const

const botProtectionSchema = z.object({
  CaptchaType: z.enum(['off', ...captchaProviders]),
  CaptchaProviderOrder: z.string().optional(),
  TurnstileSiteKey: z.string().optional(),
  TurnstileSecretKey: z.string().optional(),
  RecaptchaSiteKey: z.string().optional(),
  RecaptchaSecretKey: z.string().optional(),
  HCaptchaSiteKey: z.string().optional(),
  HCaptchaSecretKey: z.string().optional(),
  MTCaptchaSiteKey: z.string().optional(),
  MTCaptchaPrivateKey: z.string().optional(),
  AltchaHMACKey: z.string().optional(),
})

type BotProtectionFormValues = z.infer<typeof botProtectionSchema>

type BotProtectionSectionProps = {
  defaultValues: BotProtectionFormValues
  captchaFallbackEnabled: boolean
}

const providerLabels: Record<(typeof captchaProviders)[number], string> = {
  turnstile: 'Cloudflare Turnstile',
  recaptcha: 'Google reCAPTCHA v2',
  hcaptcha: 'hCaptcha',
  mtcaptcha: 'MTCaptcha',
  altcha: 'ALTCHA (proof of work)',
  image: 'Image captcha (built-in)',
}

export function BotProtectionSection({
  defaultValues,
  captchaFallbackEnabled,
}: BotProtectionSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const updateOptions = useUpdateOptionsBulk()
  const [fallbackEnabled, setFallbackEnabled] = useState(captchaFallbackEnabled)
  const [testProviders, setTestProviders] = useState<CaptchaProviderOption[]>(
    []
  )
  const [testOpen, setTestOpen] = useState(false)

  const form = useForm<BotProtectionFormValues>({
    resolver: zodResolver(botProtectionSchema),
    defaultValues,
  })

  // The parent builds `defaultValues` from the option map on every render, so
  // the old effect reset the form on every re-render and wiped the keys the
  // operator had just typed (the MTCaptcha site key disappeared before it was
  // saved). Reset only when the stored values really changed and the user has
  // no unsaved edits.
  const defaultsSignature = JSON.stringify(defaultValues)
  useEffect(() => {
    if (form.formState.isDirty) return
    form.reset(defaultValues)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [defaultsSignature])

  useEffect(() => {
    setFallbackEnabled(captchaFallbackEnabled)
  }, [captchaFallbackEnabled])

  const selectedProvider = form.watch('CaptchaType')
  const captchaEnabled = selectedProvider !== 'off'

  // The MTCaptcha client is a third-party script: warm it up (and its DNS)
  // as soon as it is the configured provider so the box does not appear
  // seconds late.
  useEffect(() => {
    if (selectedProvider === 'mtcaptcha') {
      preloadMTCaptchaScript()
    }
  }, [selectedProvider])

  // Remember the last real provider so re-enabling restores it.
  const lastProviderRef = useRef<(typeof captchaProviders)[number]>(
    defaultValues.CaptchaType === 'off'
      ? 'turnstile'
      : (defaultValues.CaptchaType as (typeof captchaProviders)[number])
  )
  useEffect(() => {
    if (selectedProvider !== 'off') {
      lastProviderRef.current = selectedProvider
    }
  }, [selectedProvider])

  const [providerOrder, setProviderOrder] = useState<string[]>(() => {
    const raw =
      defaultValues.CaptchaProviderOrder ||
      'turnstile,recaptcha,hcaptcha,mtcaptcha,altcha,image'
    const items = raw
      .split(',')
      .map((s: string) => s.trim().toLowerCase())
      .filter(Boolean)
    const defaultList = [
      'turnstile',
      'recaptcha',
      'hcaptcha',
      'mtcaptcha',
      'altcha',
      'image',
    ]
    return [...new Set([...items, ...defaultList])]
  })

  const moveOrder = (index: number, direction: 'up' | 'down') => {
    const targetIndex = direction === 'up' ? index - 1 : index + 1
    if (targetIndex < 0 || targetIndex >= providerOrder.length) return
    const newOrder = [...providerOrder]
    const temp = newOrder[index]
    newOrder[index] = newOrder[targetIndex]
    newOrder[targetIndex] = temp
    setProviderOrder(newOrder)
    form.setValue('CaptchaProviderOrder', newOrder.join(','), {
      shouldDirty: true,
    })
    if (targetIndex === 0 && newOrder[0] !== 'off') {
      form.setValue(
        'CaptchaType',
        newOrder[0] as BotProtectionFormValues['CaptchaType'],
        { shouldDirty: true }
      )
    }
  }

  const toggleCaptcha = (enabled: boolean) => {
    form.setValue('CaptchaType', enabled ? lastProviderRef.current : 'off', {
      shouldDirty: true,
    })
  }

  const openCaptchaTest = () => {
    const values = form.getValues()
    if (values.CaptchaType === 'off') {
      toast.error(t('Configure a captcha provider first'))
      return
    }
    const siteKeys: Record<string, string | undefined> = {
      turnstile: values.TurnstileSiteKey,
      recaptcha: values.RecaptchaSiteKey,
      hcaptcha: values.HCaptchaSiteKey,
      mtcaptcha: values.MTCaptchaSiteKey,
      altcha: '',
      image: '',
    }
    setTestProviders([
      { type: values.CaptchaType, siteKey: siteKeys[values.CaptchaType] ?? '' },
    ])
    setTestOpen(true)
  }

  const onSubmit = async (data: BotProtectionFormValues) => {
    // The whole card is stored in one request. Saving the fields one by one
    // made the page look like "sometimes it saves, sometimes it does not":
    // a single failing request left the provider keys unwritten while the
    // previous ones were already stored.
    const payload: Record<string, string> = {
      CaptchaType: data.CaptchaType ?? 'off',
      CaptchaProviderOrder: data.CaptchaProviderOrder ?? '',
      TurnstileSiteKey: data.TurnstileSiteKey ?? '',
      RecaptchaSiteKey: data.RecaptchaSiteKey ?? '',
      HCaptchaSiteKey: data.HCaptchaSiteKey ?? '',
      MTCaptchaSiteKey: data.MTCaptchaSiteKey ?? '',
    }
    // Secret values are never sent back to the page, so an empty field means
    // "keep the stored secret" instead of "erase it".
    if ((data.TurnstileSecretKey ?? '') !== '') {
      payload.TurnstileSecretKey = data.TurnstileSecretKey ?? ''
    }
    if ((data.RecaptchaSecretKey ?? '') !== '') {
      payload.RecaptchaSecretKey = data.RecaptchaSecretKey ?? ''
    }
    if ((data.HCaptchaSecretKey ?? '') !== '') {
      payload.HCaptchaSecretKey = data.HCaptchaSecretKey ?? ''
    }
    if ((data.MTCaptchaPrivateKey ?? '') !== '') {
      payload.MTCaptchaPrivateKey = data.MTCaptchaPrivateKey ?? ''
    }
    if ((data.AltchaHMACKey ?? '') !== '') {
      payload.AltchaHMACKey = data.AltchaHMACKey ?? ''
    }
    try {
      await updateOptions.mutateAsync(payload)
      const stored = form.getValues()
      form.reset({ ...stored, MTCaptchaPrivateKey: '' }, { keepDirty: false })
      toast.success(t('Bot protection settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const providerKeyFields = (
    siteKeyField:
      | 'TurnstileSiteKey'
      | 'RecaptchaSiteKey'
      | 'HCaptchaSiteKey'
      | 'MTCaptchaSiteKey',
    secretKeyField:
      | 'TurnstileSecretKey'
      | 'RecaptchaSecretKey'
      | 'HCaptchaSecretKey'
      | 'MTCaptchaPrivateKey',
    providerName: string
  ) => (
    <>
      <FormField
        control={form.control}
        name={siteKeyField}
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('Site Key')}</FormLabel>
            <FormControl>
              <Input
                placeholder={t('Your {{provider}} site key', {
                  provider: providerName,
                })}
                autoComplete='off'
                {...field}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name={secretKeyField}
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('Secret Key')}</FormLabel>
            <FormControl>
              <Input
                type='password'
                placeholder={t('Your {{provider}} secret key', {
                  provider: providerName,
                })}
                autoComplete='new-password'
                {...field}
              />
            </FormControl>
            <FormDescription>
              {t('Leave blank to keep the saved secret.')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
    </>
  )

  return (
    <SettingsSection title={t('Bot Protection')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)} autoComplete='off'>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOptions.isPending}
          />

          <SettingsSwitchItem>
            <SettingsSwitchContent>
              <Label>{t('Enable captcha')}</Label>
              <p className='text-muted-foreground text-sm'>
                {t(
                  'Protect login, registration, email verification and password reset with a captcha. The challenge appears in a popup when the user submits the form.'
                )}
              </p>
            </SettingsSwitchContent>
            <Switch checked={captchaEnabled} onCheckedChange={toggleCaptcha} />
          </SettingsSwitchItem>

          {captchaEnabled && (
            <>
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <Label>{t('Enable captcha fallback')}</Label>
                  <p className='text-muted-foreground text-sm'>
                    {t(
                      'If the selected captcha fails to load or its quota runs out, automatically fall back to the other configured providers, ending with the built-in image captcha. Select each provider below to enter its keys.'
                    )}
                  </p>
                </SettingsSwitchContent>
                <Switch
                  checked={fallbackEnabled}
                  onCheckedChange={(checked) => {
                    setFallbackEnabled(checked)
                    void updateOption.mutateAsync({
                      key: 'CaptchaFallbackEnabled',
                      value: String(checked),
                    })
                  }}
                />
              </SettingsSwitchItem>

              <div className='min-w-0 space-y-3'>
                <div>
                  <h4 className='text-sm font-medium'>
                    {t('Captcha fallback order')}
                  </h4>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    {t(
                      'Default order: Turnstile -> reCAPTCHA -> hCaptcha -> MTCaptcha -> ALTCHA -> Built-in image. When a provider fails the next one is used automatically. The order can be changed with the arrow buttons.'
                    )}
                  </p>
                </div>
                <div
                  className='space-y-1'
                  data-slot='captcha-fallback-order'
                  role='list'
                  aria-label={t('Captcha fallback order')}
                >
                  {providerOrder.map((providerKey, idx) => (
                    <div
                      key={providerKey}
                      role='listitem'
                      className='flex items-center justify-between gap-3 py-1.5 text-sm'
                    >
                      <div className='flex items-center gap-2'>
                        <span className='text-muted-foreground w-4 font-mono text-sm font-medium'>
                          {idx + 1}.
                        </span>
                        <span className='text-foreground text-sm font-medium'>
                          {t(
                            providerLabels[
                              providerKey as keyof typeof providerLabels
                            ] || providerKey
                          )}
                        </span>
                        {idx === 0 && (
                          <span className='bg-primary/10 text-primary rounded px-1.5 py-0.5 text-[10px] font-medium'>
                            {t('First tried (default)')}
                          </span>
                        )}
                      </div>
                      <div className='flex items-center gap-1'>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          className='h-6 w-6'
                          disabled={idx === 0}
                          aria-label={t('Move {{provider}} up', {
                            provider: t(
                              providerLabels[
                                providerKey as keyof typeof providerLabels
                              ] || providerKey
                            ),
                          })}
                          onClick={() => moveOrder(idx, 'up')}
                        >
                          <ArrowUp className='h-3.5 w-3.5' />
                        </Button>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          className='h-6 w-6'
                          disabled={idx === providerOrder.length - 1}
                          aria-label={t('Move {{provider}} down', {
                            provider: t(
                              providerLabels[
                                providerKey as keyof typeof providerLabels
                              ] || providerKey
                            ),
                          })}
                          onClick={() => moveOrder(idx, 'down')}
                        >
                          <ArrowDown className='h-3.5 w-3.5' />
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              </div>

              <FormField
                control={form.control}
                name='CaptchaType'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Captcha provider')}</FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger>
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent alignItemWithTrigger={false}>
                        {captchaProviders.map((provider) => (
                          <SelectItem key={provider} value={provider}>
                            {t(providerLabels[provider])}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {selectedProvider === 'turnstile' &&
                providerKeyFields(
                  'TurnstileSiteKey',
                  'TurnstileSecretKey',
                  'Turnstile'
                )}
              {selectedProvider === 'recaptcha' &&
                providerKeyFields(
                  'RecaptchaSiteKey',
                  'RecaptchaSecretKey',
                  'reCAPTCHA'
                )}
              {selectedProvider === 'hcaptcha' &&
                providerKeyFields(
                  'HCaptchaSiteKey',
                  'HCaptchaSecretKey',
                  'hCaptcha'
                )}
              {selectedProvider === 'mtcaptcha' &&
                providerKeyFields(
                  'MTCaptchaSiteKey',
                  'MTCaptchaPrivateKey',
                  'MTCaptcha'
                )}
              {selectedProvider === 'altcha' && (
                <FormField
                  control={form.control}
                  name='AltchaHMACKey'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('ALTCHA HMAC key (optional)')}</FormLabel>
                      <FormControl>
                        <Input
                          autoComplete='new-password'
                          placeholder={t(
                            'A long random secret, for example 64 hex characters'
                          )}
                          type='password'
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>
                        {t(
                          'ALTCHA is open source and runs on your own server: the widget solves a proof-of-work challenge signed with this key. No account or external service is needed. Leave the field empty to sign the challenges with the installation secret.'
                        )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}
              {selectedProvider === 'image' && (
                <FormDescription>
                  {t(
                    'The image captcha is generated on the server and needs no external keys.'
                  )}
                </FormDescription>
              )}

              <div>
                <Button
                  type='button'
                  variant='outline'
                  onClick={openCaptchaTest}
                >
                  {t('Test captcha')}
                </Button>
                <p className='text-muted-foreground mt-2 text-sm'>
                  {t(
                    'Opens the verification popup for the selected provider, exactly as your users will see it.'
                  )}
                </p>
              </div>
            </>
          )}
        </SettingsForm>
      </Form>

      <CaptchaDialog
        open={testOpen}
        onOpenChange={setTestOpen}
        providers={testProviders}
        onVerified={() => {
          setTestOpen(false)
          toast.success(t('Captcha verified successfully'))
        }}
      />
    </SettingsSection>
  )
}
