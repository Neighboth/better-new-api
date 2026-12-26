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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api } from '@/lib/api'
import { formatTimestampRelative } from '@/lib/format'

import {
  SettingsForm,
  SettingsFormGrid,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

interface ArtificialAnalysisStatus {
  configured: boolean
  sync_interval_minutes: number
  daily_limit: number
  requests_today: number
  remaining_today: number
  last_attempt_at: number
  last_success_at: number
  last_error: string
  total_models: number
}

export function ArtificialAnalysisSettingsSection(props: {
  defaultValues: {
    apiKey: string
    syncIntervalMinutes: number
    dailyLimit: number
  }
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const updateOptions = useUpdateOptionsBulk()
  const [apiKey, setApiKey] = useState(props.defaultValues.apiKey ?? '')
  const [intervalMinutes, setIntervalMinutes] = useState(
    String(props.defaultValues.syncIntervalMinutes ?? 30)
  )
  const [dailyLimit, setDailyLimit] = useState(
    String(props.defaultValues.dailyLimit ?? 90)
  )
  const [syncing, setSyncing] = useState(false)

  useEffect(() => {
    setApiKey(props.defaultValues.apiKey ?? '')
    setIntervalMinutes(String(props.defaultValues.syncIntervalMinutes ?? 30))
    setDailyLimit(String(props.defaultValues.dailyLimit ?? 90))
  }, [
    props.defaultValues.apiKey,
    props.defaultValues.syncIntervalMinutes,
    props.defaultValues.dailyLimit,
  ])

  const statusQuery = useQuery({
    queryKey: ['artificial-analysis-status'],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: ArtificialAnalysisStatus
      }>('/api/option/artificial-analysis/status')
      return res.data?.success ? res.data.data : undefined
    },
    staleTime: 15_000,
  })
  const status = statusQuery.data

  const parsedInterval = Number(intervalMinutes)
  const parsedLimit = Number(dailyLimit)
  const validInterval =
    Number.isInteger(parsedInterval) &&
    parsedInterval >= 5 &&
    parsedInterval <= 1440
  const validLimit =
    Number.isInteger(parsedLimit) && parsedLimit >= 1 && parsedLimit <= 90

  const handleSave = async () => {
    if (!validInterval || !validLimit) return
    try {
      await updateOptions.mutateAsync({
        'artificial_analysis_setting.api_key': apiKey.trim(),
        'artificial_analysis_setting.sync_interval_minutes':
          String(parsedInterval),
        'artificial_analysis_setting.daily_limit': String(parsedLimit),
      })
      toast.success(t('Artificial Analysis settings saved successfully'))
      void queryClient.invalidateQueries({
        queryKey: ['artificial-analysis-status'],
      })
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const syncNow = async () => {
    setSyncing(true)
    try {
      const res = await api.post<{
        success: boolean
        message?: string
        data?: ArtificialAnalysisStatus
      }>('/api/option/artificial-analysis/sync')
      if (res.data?.success) {
        toast.success(t('Artificial Analysis sync started'))
      } else {
        toast.error(res.data?.message || t('Artificial Analysis sync failed'))
      }
      void queryClient.invalidateQueries({
        queryKey: ['artificial-analysis-status'],
      })
    } catch {
      toast.error(t('Artificial Analysis sync failed'))
    } finally {
      setSyncing(false)
    }
  }

  return (
    <SettingsSection title={t('Artificial Analysis')}>
      <SettingsForm
        onSubmit={(event) => {
          event.preventDefault()
          void handleSave()
        }}
      >
        <SettingsPageFormActions
          isSaving={updateOptions.isPending}
          isSaveDisabled={!validInterval || !validLimit}
          onSave={() => void handleSave()}
        />

        <p className='text-muted-foreground text-xs'>
          {t(
            'Benchmark data is fetched on the configured interval within the daily limit and cached for model details.'
          )}
        </p>

        <SettingsFormGrid>
          <div className='space-y-1.5 lg:col-span-2'>
            <Label htmlFor='aa-api-key'>{t('API key')}</Label>
            <Input
              id='aa-api-key'
              type='password'
              autoComplete='off'
              value={apiKey}
              onChange={(event) => setApiKey(event.target.value)}
              placeholder='x-api-key'
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='aa-interval'>{t('Sync interval (minutes)')}</Label>
            <Input
              id='aa-interval'
              type='number'
              min={5}
              max={1440}
              value={intervalMinutes}
              onChange={(event) => setIntervalMinutes(event.target.value)}
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='aa-limit'>
              {t('Daily request limit (maximum 90)')}
            </Label>
            <Input
              id='aa-limit'
              type='number'
              min={1}
              max={90}
              value={dailyLimit}
              onChange={(event) => setDailyLimit(event.target.value)}
            />
          </div>
        </SettingsFormGrid>

        <div className='bg-muted/30 grid gap-2 rounded-lg border p-3 text-xs sm:grid-cols-2 lg:grid-cols-4'>
          <div>
            {t('Requests today')}:{' '}
            <b>
              {status?.requests_today ?? 0} / {status?.daily_limit ?? 90}
            </b>
          </div>
          <div>
            {t('Cached models')}: <b>{status?.total_models ?? 0}</b>
          </div>
          <div>
            {t('Last sync')}:{' '}
            <b>
              {status?.last_success_at
                ? formatTimestampRelative(status.last_success_at)
                : t('Never')}
            </b>
          </div>
          <div className='flex items-center justify-end'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={syncing || !status?.configured}
              onClick={() => void syncNow()}
            >
              {syncing ? (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              ) : (
                <RefreshCw className='mr-1.5 h-3.5 w-3.5' />
              )}
              {t('Sync now')}
            </Button>
          </div>
          {status?.last_error ? (
            <div className='text-destructive sm:col-span-2 lg:col-span-4'>
              {t('Last error')}: {status.last_error}
            </div>
          ) : null}
        </div>
      </SettingsForm>
    </SettingsSection>
  )
}
