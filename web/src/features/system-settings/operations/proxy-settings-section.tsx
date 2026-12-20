/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.
*/
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsDescription,
  SettingsSwitchItem,
  SettingsSwitchContent,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

export interface ProxySettingsDefaults {
  ProxyPoolEnabled?: boolean
  ProxyAutoTestIntervalMinutes?: number
  ProxyAutoDisableUnhealthy?: boolean
  ProxySourceRefreshEnabled?: boolean
}

export function ProxySettingsSection({
  defaultValues,
}: {
  defaultValues?: ProxySettingsDefaults
}) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()

  const [enabled, setEnabled] = useState(
    defaultValues?.ProxyPoolEnabled ?? true
  )
  const [interval, setInterval] = useState(
    String(defaultValues?.ProxyAutoTestIntervalMinutes ?? 60)
  )
  const validInterval =
    /^\d+$/.test(interval) && Number(interval) >= 1 && Number(interval) <= 1440
  const [autoDisable, setAutoDisable] = useState(
    defaultValues?.ProxyAutoDisableUnhealthy ?? false
  )
  const [sourceRefresh, setSourceRefresh] = useState(
    defaultValues?.ProxySourceRefreshEnabled ?? true
  )
  const poolSwitchId = useId()
  const autoDisableSwitchId = useId()
  const sourceRefreshSwitchId = useId()

  const handleSave = async () => {
    if (!validInterval) return
    try {
      await updateOptions.mutateAsync({
        ProxyPoolEnabled: String(enabled),
        ProxyAutoTestIntervalMinutes: String(interval),
        ProxyAutoDisableUnhealthy: String(autoDisable),
        ProxySourceRefreshEnabled: String(sourceRefresh),
      })
      toast.success(t('Proxy settings saved successfully'))
    } catch {
      toast.error(t('Failed to save proxy settings'))
    }
  }

  return (
    <SettingsSection title={t('Proxy Settings')}>
      <SettingsForm
        onSubmit={(e) => {
          e.preventDefault()
          void handleSave()
        }}
      >
        <SettingsPageFormActions
          isSaving={updateOptions.isPending}
          isSaveDisabled={!validInterval}
          onSave={() => void handleSave()}
        />

        <div className='space-y-4'>
          <SettingsSwitchItem>
            <SettingsSwitchContent>
              <Label htmlFor={poolSwitchId}>{t('Enable Proxy Pool')}</Label>
              <SettingsDescription>
                {t(
                  'Activates proxy pool sticky balancing and routing for multi-key channels.'
                )}
              </SettingsDescription>
            </SettingsSwitchContent>
            <Switch
              id={poolSwitchId}
              checked={enabled}
              onCheckedChange={setEnabled}
            />
          </SettingsSwitchItem>

          <div className='space-y-2'>
            <Label htmlFor='proxy-health-interval'>
              {t('Health check interval (minutes)')}
            </Label>
            <SettingsDescription>
              {t(
                'Checks measure latency and egress IP. Results expire after two intervals. Rate limits pause checks.'
              )}
            </SettingsDescription>
            <Input
              id='proxy-health-interval'
              aria-invalid={!validInterval}
              type='number'
              min={1}
              max={1440}
              value={interval}
              onChange={(e) => setInterval(e.target.value)}
              className='max-w-[200px]'
            />
          </div>

          <SettingsSwitchItem>
            <SettingsSwitchContent>
              <Label htmlFor={autoDisableSwitchId}>
                {t('Auto-Disable Failing Proxies')}
              </Label>
              <SettingsDescription>
                {t(
                  'Automatically disables failing proxies when automated test encounters connection timeout or errors, and re-enables them when healthy.'
                )}
              </SettingsDescription>
            </SettingsSwitchContent>
            <Switch
              id={autoDisableSwitchId}
              checked={autoDisable}
              onCheckedChange={setAutoDisable}
            />
          </SettingsSwitchItem>

          <SettingsSwitchItem>
            <SettingsSwitchContent>
              <Label htmlFor={sourceRefreshSwitchId}>
                {t('Refresh Public Proxy Lists Every 12 Hours')}
              </Label>
              <SettingsDescription>
                {t(
                  'Fetches maintained public proxy lists every 12 hours, with a startup check after one minute. GitHub files require a commit within 3 days. Rate limits, stale files and failing sources may skip a refresh; downloaded entries still need health checks.'
                )}
              </SettingsDescription>
            </SettingsSwitchContent>
            <Switch
              id={sourceRefreshSwitchId}
              checked={sourceRefresh}
              onCheckedChange={setSourceRefresh}
            />
          </SettingsSwitchItem>
        </div>
      </SettingsForm>
    </SettingsSection>
  )
}
