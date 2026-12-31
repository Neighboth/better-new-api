import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import {
  hourlyTelemetrySeries,
  type ModelTelemetry,
} from '../lib/model-telemetry'
import { ModelMetricChart } from './model-metric-chart'

export function ModelDetailsActivity(props: { telemetry?: ModelTelemetry }) {
  const { t } = useTranslation()
  const [mode, setMode] = useState<'tokens' | 'requests'>('tokens')
  const hours = hourlyTelemetrySeries(props.telemetry?.series ?? [])
  const tokenFields = [
    { key: 'prompt_tokens', label: t('Prompt tokens') },
    { key: 'reasoning_tokens', label: t('Reasoning tokens') },
    { key: 'completion_tokens', label: t('Completion tokens') },
  ] as const
  const points = hours.flatMap((point) => {
    if (mode === 'requests') {
      return [
        {
          ts: point.ts,
          series: t('Requests'),
          value: 'requests' in point ? point.requests : null,
        },
      ]
    }
    return tokenFields.map((field) => ({
      ts: point.ts,
      series: field.label,
      value:
        'usage_requests' in point && point.usage_requests > 0
          ? point[field.key]
          : null,
    }))
  })
  const errorPoints = hours.map((point) => {
    if (!('requests' in point) || point.requests <= 0) {
      return { ts: point.ts, series: t('Error rate'), value: null }
    }
    return {
      ts: point.ts,
      series: t('Error rate'),
      value: (point.failed / point.requests) * 100,
    }
  })
  const cacheObserved =
    props.telemetry?.series.some((point) => point.cache_observed) ?? false
  const cachePoints = hours.map((point) => {
    if (!('cache_observed' in point) || !point.cache_observed) {
      return { ts: point.ts, series: t('Cached input tokens'), value: null }
    }
    return {
      ts: point.ts,
      series: t('Cached input tokens'),
      value: point.cache_read_tokens,
    }
  })

  return (
    <div className='space-y-3'>
      <div
        role='group'
        aria-label={t('Activity metric')}
        className='flex gap-1'
      >
        <Button
          size='sm'
          variant={mode === 'tokens' ? 'default' : 'outline'}
          aria-pressed={mode === 'tokens'}
          onClick={() => setMode('tokens')}
        >
          {t('Tokens')}
        </Button>
        <Button
          size='sm'
          variant={mode === 'requests' ? 'default' : 'outline'}
          aria-pressed={mode === 'requests'}
          onClick={() => setMode('requests')}
        >
          {t('Requests')}
        </Button>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Observed requests and original provider usage, not billing-adjusted tokens. Completion excludes reasoning tokens; missing usage is not zero.'
        )}
      </p>
      <ModelMetricChart
        title={mode === 'tokens' ? t('Token activity') : t('Request activity')}
        points={points}
      />
      <div className='grid gap-3 xl:grid-cols-2'>
        <ModelMetricChart
          title={t('Request error rate')}
          points={errorPoints}
          percent
          unit='%'
        />
        {cacheObserved && (
          <ModelMetricChart
            title={t('Cache read tokens')}
            points={cachePoints}
          />
        )}
      </div>
      {props.telemetry && (
        <p className='text-muted-foreground text-xs'>
          {t('Usage reported for {{covered}} of {{total}} requests', {
            covered: props.telemetry.total.usage_requests,
            total: props.telemetry.total.requests,
          })}
        </p>
      )}
    </div>
  )
}
