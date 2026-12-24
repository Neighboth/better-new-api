import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import {
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'
import type { AuthSettings } from '../types'

type LimitField = {
  enabledKey: keyof AuthSettings
  valueKey: keyof AuthSettings
  title: string
  description: string
  valueLabel: string
  min: number
  max: number
}

const limitFields: LimitField[] = [
  {
    enabledKey: 'public_auth_setting.mail_global_hourly_enabled',
    valueKey: 'public_auth_setting.mail_global_hourly_limit',
    title: 'Global mail requests',
    description:
      'Maximum mail-related public requests across all clients per hour.',
    valueLabel: 'Requests per hour',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.mail_ip_daily_enabled',
    valueKey: 'public_auth_setting.mail_ip_daily_limit',
    title: 'Mail requests per IP',
    description: 'Maximum mail-related public requests per IP address per day.',
    valueLabel: 'Requests per day',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.register_global_hourly_enabled',
    valueKey: 'public_auth_setting.register_global_hourly_limit',
    title: 'Global registrations',
    description: 'Maximum registration attempts across all clients per hour.',
    valueLabel: 'Attempts per hour',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.register_ip_daily_enabled',
    valueKey: 'public_auth_setting.register_ip_daily_limit',
    title: 'Registrations per IP',
    description: 'Maximum registration attempts per IP address per day.',
    valueLabel: 'Attempts per day',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.recipient_cooldown_enabled',
    valueKey: 'public_auth_setting.recipient_cooldown_seconds',
    title: 'Recipient cooldown',
    description: 'Minimum wait between mail requests to the same recipient.',
    valueLabel: 'Cooldown (seconds)',
    min: 1,
    max: 86400,
  },
  {
    enabledKey: 'public_auth_setting.recipient_daily_enabled',
    valueKey: 'public_auth_setting.recipient_daily_limit',
    title: 'Daily recipient limit',
    description: 'Maximum mail requests sent to the same recipient per day.',
    valueLabel: 'Requests per day',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.email_verification_rate_enabled',
    valueKey: 'public_auth_setting.email_verification_rate_max',
    title: 'Email verification burst limit',
    description:
      'Maximum verification requests from one IP in the configured short window.',
    valueLabel: 'Requests in window',
    min: 0,
    max: 1_000_000,
  },
  {
    enabledKey: 'public_auth_setting.email_verification_daily_enabled',
    valueKey: 'public_auth_setting.email_verification_daily_max',
    title: 'Email verification daily limit',
    description: 'Maximum email verification requests from one IP per day.',
    valueLabel: 'Requests per day',
    min: 0,
    max: 1_000_000,
  },
]

type Props = {
  settings: AuthSettings
}

export function PublicAuthLimitsSection(props: Props) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()
  const [values, setValues] = useState<Record<string, string | boolean>>({})

  useEffect(() => {
    const next: Record<string, string | boolean> = {}
    for (const field of limitFields) {
      next[field.enabledKey] = Boolean(props.settings[field.enabledKey])
      next[field.valueKey] = String(props.settings[field.valueKey] ?? 0)
    }
    next['public_auth_setting.email_verification_rate_window_seconds'] = String(
      props.settings[
        'public_auth_setting.email_verification_rate_window_seconds'
      ] ?? 30
    )
    setValues(next)
  }, [props.settings])

  const save = () => {
    const payload: Record<string, string | boolean | number> = {}
    for (const field of limitFields) {
      payload[field.enabledKey] = Boolean(values[field.enabledKey])
      payload[field.valueKey] = Number(values[field.valueKey] ?? 0)
    }
    payload['public_auth_setting.email_verification_rate_window_seconds'] =
      Number(
        values['public_auth_setting.email_verification_rate_window_seconds'] ??
          30
      )
    void updateOptions.mutateAsync(payload)
  }

  return (
    <SettingsSection title={t('Public authentication limits')}>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Tune public registration and email-verification abuse limits. Turning off a limit removes only that counter; a separate in-flight safety ceiling remains enabled.'
        )}
      </p>
      <div className='space-y-4'>
        {limitFields.map((field) => (
          <div key={field.enabledKey} className='space-y-2'>
            <SettingsSwitchItem>
              <SettingsSwitchContent>
                <Label>{t(field.title)}</Label>
                <p className='text-muted-foreground text-sm'>
                  {t(field.description)}
                </p>
              </SettingsSwitchContent>
              <Switch
                checked={Boolean(values[field.enabledKey])}
                onCheckedChange={(checked) =>
                  setValues((current) => ({
                    ...current,
                    [field.enabledKey]: checked,
                  }))
                }
                aria-label={t('Enable {{limit}}', { limit: t(field.title) })}
              />
            </SettingsSwitchItem>
            <div className='max-w-[220px] space-y-1.5'>
              <Label htmlFor={field.valueKey} className='text-xs'>
                {t(field.valueLabel)}
              </Label>
              <Input
                id={field.valueKey}
                type='number'
                min={field.min}
                max={field.max}
                value={String(values[field.valueKey] ?? '')}
                disabled={values[field.enabledKey] !== true}
                onChange={(event) =>
                  setValues((current) => ({
                    ...current,
                    [field.valueKey]: event.target.value,
                  }))
                }
              />
            </div>
          </div>
        ))}
        <div className='max-w-[220px] space-y-1.5'>
          <Label htmlFor='email-verification-window' className='text-xs'>
            {t('Verification window (seconds)')}
          </Label>
          <Input
            id='email-verification-window'
            type='number'
            min={1}
            max={86400}
            disabled={
              values['public_auth_setting.email_verification_rate_enabled'] !==
              true
            }
            value={String(
              values[
                'public_auth_setting.email_verification_rate_window_seconds'
              ] ?? 30
            )}
            onChange={(event) =>
              setValues((current) => ({
                ...current,
                'public_auth_setting.email_verification_rate_window_seconds':
                  event.target.value,
              }))
            }
          />
        </div>
      </div>
      <div className='flex justify-end'>
        <Button onClick={save} disabled={updateOptions.isPending}>
          {updateOptions.isPending ? t('Saving...') : t('Save settings')}
        </Button>
      </div>
    </SettingsSection>
  )
}
