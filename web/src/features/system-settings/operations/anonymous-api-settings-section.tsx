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
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'

import {
  SettingsDescription,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

function parseModelList(raw: string): string[] {
  try {
    const parsed = JSON.parse(raw) as unknown
    if (Array.isArray(parsed)) {
      return parsed
        .map((item) => (typeof item === 'string' ? item.trim() : ''))
        .filter(Boolean)
    }
  } catch {
    // fall through to the comma separated fallback
  }
  return raw
    .split(/[,\n]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

export function AnonymousAPISettingsSection(props: {
  defaultValues: {
    enabled: boolean
    minuteLimit: number
    hourLimit: number
    dayLimit: number
    models: string
  }
}) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()
  const { modelOptions, modelEmptyText } = useSiteModelOptions()

  const [enabled, setEnabled] = useState(props.defaultValues.enabled)
  const [minuteLimit, setMinuteLimit] = useState(
    String(props.defaultValues.minuteLimit)
  )
  const [hourLimit, setHourLimit] = useState(
    String(props.defaultValues.hourLimit)
  )
  const [dayLimit, setDayLimit] = useState(String(props.defaultValues.dayLimit))
  const [models, setModels] = useState<string[]>(() =>
    parseModelList(props.defaultValues.models)
  )
  const [pickerValue, setPickerValue] = useState('')

  useEffect(() => {
    setEnabled(props.defaultValues.enabled)
    setMinuteLimit(String(props.defaultValues.minuteLimit))
    setHourLimit(String(props.defaultValues.hourLimit))
    setDayLimit(String(props.defaultValues.dayLimit))
    setModels(parseModelList(props.defaultValues.models))
  }, [
    props.defaultValues.enabled,
    props.defaultValues.minuteLimit,
    props.defaultValues.hourLimit,
    props.defaultValues.dayLimit,
    props.defaultValues.models,
  ])

  const options = useMemo(() => {
    const seen = new Set(models)
    return modelOptions.filter((option) => !seen.has(option.value))
  }, [modelOptions, models])

  const minute = Number(minuteLimit)
  const hour = Number(hourLimit)
  const day = Number(dayLimit)
  const validLimits = [minute, hour, day].every(
    (value) => Number.isInteger(value) && value >= 1 && value <= 1000000
  )

  const handleSave = async () => {
    if (!validLimits) return
    try {
      await updateOptions.mutateAsync({
        'anonymous_api_setting.enabled': String(enabled),
        'anonymous_api_setting.minute_limit': String(minute),
        'anonymous_api_setting.hour_limit': String(hour),
        'anonymous_api_setting.day_limit': String(day),
        'anonymous_api_setting.models': JSON.stringify(models),
      })
      toast.success(t('Anonymous API settings saved successfully'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  return (
    <SettingsSection title={t('Anonymous API')}>
      <SettingsForm
        onSubmit={(event) => {
          event.preventDefault()
          void handleSave()
        }}
      >
        <SettingsPageFormActions
          isSaving={updateOptions.isPending}
          isSaveDisabled={!validLimits}
          onSave={() => void handleSave()}
        />

        <SettingsSwitchItem>
          <SettingsSwitchContent>
            <Label>{t('Allow requests without an API key')}</Label>
            <SettingsDescription>
              {t(
                'Only the selected models can be called without a key. Limits are applied per client IP.'
              )}
            </SettingsDescription>
          </SettingsSwitchContent>
          <Switch checked={enabled} onCheckedChange={setEnabled} />
        </SettingsSwitchItem>

        <SettingsFormGrid>
          <div className='space-y-1.5'>
            <Label htmlFor='anon-minute-limit'>
              {t('Requests per minute')}
            </Label>
            <Input
              id='anon-minute-limit'
              type='number'
              min={1}
              value={minuteLimit}
              onChange={(event) => setMinuteLimit(event.target.value)}
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='anon-hour-limit'>{t('Requests per hour')}</Label>
            <Input
              id='anon-hour-limit'
              type='number'
              min={1}
              value={hourLimit}
              onChange={(event) => setHourLimit(event.target.value)}
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='anon-day-limit'>{t('Requests per day')}</Label>
            <Input
              id='anon-day-limit'
              type='number'
              min={1}
              value={dayLimit}
              onChange={(event) => setDayLimit(event.target.value)}
            />
          </div>
        </SettingsFormGrid>

        <div className='space-y-2'>
          <Label>{t('Allowed models')}</Label>
          <Combobox
            id='anonymous-api-models'
            options={options}
            value={pickerValue}
            onValueChange={(next) => {
              const picked = next ?? ''
              setPickerValue('')
              if (!picked || models.includes(picked)) return
              setModels((current) => [...current, picked])
            }}
            placeholder={t('Search models to allow...')}
            emptyText={modelEmptyText}
            className='w-full'
          />
          {models.length === 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t('No models selected yet.')}
            </p>
          ) : (
            <div className='flex flex-wrap gap-1.5'>
              {models.map((name) => (
                <span
                  key={name}
                  className='bg-muted inline-flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-xs'
                >
                  {name}
                  <button
                    type='button'
                    className='text-muted-foreground hover:text-foreground'
                    aria-label={`${t('Remove')} ${name}`}
                    onClick={() =>
                      setModels((current) =>
                        current.filter((item) => item !== name)
                      )
                    }
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>
          )}
        </div>
      </SettingsForm>
    </SettingsSection>
  )
}
