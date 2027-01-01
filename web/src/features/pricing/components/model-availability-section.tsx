import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { formatUptimePct } from '@/features/performance-metrics/lib/format'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { getModelOfficialStatus } from '../lib/model-status'
import {
  hourlyTelemetrySeries,
  type ModelTelemetry,
} from '../lib/model-telemetry'
import { ModelMetricChart } from './model-metric-chart'

const STATUS_LABEL_KEYS: Record<string, string> = {
  operational: 'Operational',
  degraded: 'Degraded performance',
  partial_outage: 'Partial outage',
  full_outage: 'Major outage',
  maintenance: 'Under maintenance',
  incident: 'Active incident',
  degraded_performance: 'Degraded performance',
  major_outage: 'Major outage',
  under_maintenance: 'Under maintenance',
}

export function ModelAvailabilitySection(props: {
  modelName: string
  provider?: string
  component?: string
  telemetry?: ModelTelemetry
}) {
  const { t } = useTranslation()
  const enabled = Boolean(props.provider && props.component)
  const officialQuery = useQuery({
    queryKey: ['model-official-status', props.provider, props.component, 24],
    queryFn: () =>
      getModelOfficialStatus(props.provider ?? '', props.component ?? '', 24),
    enabled,
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const slots = hourlyTelemetrySeries(props.telemetry?.series ?? [])
  const officialByTs = new Map(
    (officialQuery.data?.series ?? []).map((point) => [point.ts, point])
  )
  const siteName = useSystemConfigStore((state) => state.config.systemName)
  const localSeriesName = siteName || t('This site')
  const officialSeriesName = officialQuery.data
    ? t('{{provider}} Official', { provider: officialQuery.data.provider_name })
    : t('Official availability')

  const hasLocal =
    props.telemetry?.total.requests != null &&
    props.telemetry.total.requests > 0
  const localAvailability = props.telemetry?.total.availability
  const hasOfficial = Boolean(officialQuery.data)
  if (!hasLocal && !hasOfficial && !officialQuery.isError) return null

  const points = slots.flatMap((slot) => {
    const values = []
    if (hasLocal) {
      const measured = 'requests' in slot && slot.requests > 0
      values.push({
        ts: slot.ts,
        series: localSeriesName,
        value: measured ? (slot.availability ?? null) : null,
      })
    }
    if (hasOfficial) {
      values.push({
        ts: slot.ts,
        series: officialSeriesName,
        value: officialByTs.get(slot.ts)?.availability ?? null,
      })
    }
    return values
  })

  const currentStatus = officialQuery.data?.current_status ?? ''
  const statusLabel = Object.hasOwn(STATUS_LABEL_KEYS, currentStatus)
    ? STATUS_LABEL_KEYS[currentStatus]
    : 'Unknown'
  const publishedUptime = officialQuery.data?.published_uptime

  return (
    <section className='space-y-3 rounded-xl border p-4'>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <h2 className='text-sm font-semibold'>{t('Availability')}</h2>
          {hasLocal && (
            <p className='mt-1 font-mono text-sm'>
              {localSeriesName} · 24h:{' '}
              {localAvailability == null ? '-' : formatUptimePct(localAvailability)}
            </p>
          )}
          <p className='text-muted-foreground mt-1 max-w-3xl text-xs'>
            {t(
              'Local availability is successful requests divided by observed requests. Official availability is published incident-free time, not a request-success rate. Missing observations remain gaps.'
            )}
          </p>
        </div>
        {officialQuery.data && (
          <div className='flex flex-col items-end gap-1 text-right'>
            <span
              className={cn(
                'rounded-full border px-2 py-0.5 text-[11px] font-semibold',
                statusLabel === 'Unknown' && 'text-muted-foreground',
                statusLabel === 'Operational' &&
                  'text-emerald-600 dark:text-emerald-400',
                statusLabel === 'Major outage' &&
                  'text-red-600 dark:text-red-400',
                !['Unknown', 'Operational', 'Major outage'].includes(
                  statusLabel
                ) && 'text-amber-700 dark:text-amber-400'
              )}
            >
              {t(statusLabel)}
            </span>
            {publishedUptime != null && (
              <span className='text-muted-foreground font-mono text-xs'>
                {t('Published uptime')}: {formatUptimePct(publishedUptime)}
              </span>
            )}
          </div>
        )}
      </div>

      {officialQuery.isError && (
        <p role='status' className='text-xs text-amber-600'>
          {t(
            'Official status is temporarily unavailable; local measurements remain visible.'
          )}
        </p>
      )}

      <ModelMetricChart
        title={t('Hourly request success rate · 0–100%')}
        points={points}
        percent
        unit='%'
      />
    </section>
  )
}
