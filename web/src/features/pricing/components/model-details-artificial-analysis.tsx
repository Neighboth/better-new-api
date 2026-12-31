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
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, ExternalLink, RefreshCw } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  formatLatency,
  formatThroughput,
} from '@/features/performance-metrics/lib/format'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatTimestampRelative } from '@/lib/format'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  buildArtificialAnalysisComparisonOptions,
  buildArtificialAnalysisRadar,
  buildArtificialAnalysisReport,
  formatMetricValue,
  getArtificialAnalysisCreatorIcon,
  type ArtificialAnalysisComparisonModel,
  type MetricCategoryId,
  type MetricHighlight,
  type MetricRow,
} from '../lib/artificial-analysis'
import { isDynamicPricingModel } from '../lib/dynamic-price'
import {
  percentileValue,
  type Percentile,
  type TelemetryStats,
} from '../lib/model-telemetry'
import { formatPrice } from '../lib/price'
import type { PricingModel } from '../types'
import {
  BenchmarkBars,
  CapabilityRadarChart,
  ModelComparisonChart,
} from './model-details-artificial-analysis-charts'

interface ArtificialAnalysisEntry {
  external_id: string
  slug?: string
  name: string
  creator?: string
  updated_at?: number
  rank?: number
  ranked_models?: number
  data?: unknown
  comparisons?: ArtificialAnalysisComparisonModel[]
}

function HighlightCard(props: {
  item: MetricHighlight
  hint?: string
  siteValue?: string
  siteName?: string
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const official = ['price', 'speed', 'latency'].includes(props.item.kind)
  return (
    <div
      role='group'
      aria-label={t(props.item.labelKey)}
      className='min-w-0 py-3'
    >
      <div className='text-muted-foreground text-[11px] wrap-anywhere'>
        {t(props.item.labelKey)}
        {official ? ` (${t('Official API')})` : ''}
      </div>
      <div className='font-mono text-base font-semibold tabular-nums'>
        {formatMetricValue(props.item.value, props.item.key, {
          t,
          locale,
          kind: props.item.kind,
        })}
      </div>
      {props.siteValue && (
        <div className='text-muted-foreground mt-1 text-[11px] wrap-anywhere'>
          <span className='font-mono tabular-nums'>{props.siteValue}</span>{' '}
          {props.siteName} ({t('this site')})
        </div>
      )}
      {props.hint && (
        <div className='text-muted-foreground truncate text-[10px]'>
          {props.hint}
        </div>
      )}
    </div>
  )
}

export function ModelDetailsArtificialAnalysis(props: {
  model: PricingModel
  selectedGroup?: string
  localMetrics?: TelemetryStats
  percentile?: Percentile
}) {
  const { t, i18n } = useTranslation()
  const siteName = useSystemConfigStore((state) => state.config.systemName)
  const locale = toIntlLocale(i18n.language)
  const [showAllRows, setShowAllRows] = useState(false)
  const [activeCategoryId, setActiveCategoryId] =
    useState<MetricCategoryId | null>(null)
  const [comparisonMetricId, setComparisonMetricId] = useState<string | null>(
    null
  )
  const entryQuery = useQuery({
    queryKey: [
      'artificial-analysis-model',
      props.model.model_name,
      props.model.artificial_analysis_id ?? '',
    ],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: ArtificialAnalysisEntry | null
      }>('/api/artificial-analysis/model', {
        params: {
          name: props.model.model_name,
          ...(props.model.artificial_analysis_id
            ? { id: props.model.artificial_analysis_id }
            : {}),
        },
      })
      return res.data?.success ? (res.data.data ?? null) : null
    },
    staleTime: 5 * 60 * 1000,
    retry: false,
    enabled: !props.model.artificial_analysis_disabled,
  })

  const entry = entryQuery.data ?? null
  const comparisons = useMemo(() => entry?.comparisons ?? [], [entry])
  const report = useMemo(
    () => buildArtificialAnalysisReport(entry?.data),
    [entry]
  )
  const comparisonOptions = useMemo(() => {
    if (!entry) return []
    return buildArtificialAnalysisComparisonOptions(
      report,
      {
        name: entry.name,
        creator: entry.creator,
        slug: entry.slug || entry.external_id,
      },
      comparisons
    )
  }, [comparisons, entry, report])
  const radar = useMemo(() => {
    if (!entry) return null
    return buildArtificialAnalysisRadar(report, comparisons)
  }, [comparisons, entry, report])
  const overviewRows = useMemo(() => {
    const included = new Set<MetricCategoryId>([
      'indices',
      'knowledge',
      'coding',
      'math',
      'agentic',
      'multimodal',
    ])
    return report.categories
      .filter((category) => included.has(category.id))
      .flatMap((category) => category.rows)
      .filter(
        (row): row is MetricRow & { value: number } =>
          typeof row.value === 'number' && Number.isFinite(row.value)
      )
      .slice(0, 16)
  }, [report])

  if (props.model.artificial_analysis_disabled) return null
  if (entryQuery.isError) {
    return (
      <section
        aria-label={t('Artificial Analysis')}
        className='bg-card/60 rounded-xl border p-4 shadow-sm'
      >
        <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
          <span className='text-muted-foreground inline-flex items-center gap-1.5'>
            <AlertTriangle className='size-3.5' aria-hidden='true' />
            {t('Artificial Analysis data could not be loaded.')}
          </span>
          <button
            type='button'
            className='text-primary inline-flex items-center gap-1 hover:underline disabled:opacity-50'
            disabled={entryQuery.isFetching}
            onClick={() => void entryQuery.refetch()}
          >
            <RefreshCw
              className={cn('size-3', entryQuery.isFetching && 'animate-spin')}
              aria-hidden='true'
            />
            {t('Retry')}
          </button>
        </div>
      </section>
    )
  }
  if (!entry) return null

  const hasIntelligenceHighlight = report.scoreHighlights.some(
    (item) => item.labelKey === 'Intelligence Index'
  )
  const rankHint =
    hasIntelligenceHighlight && entry.rank && entry.ranked_models
      ? t('Rank #{{rank}} of {{total}}', {
          rank: entry.rank,
          total: entry.ranked_models,
        })
      : undefined
  const modelSlug = entry.slug || entry.external_id
  const activeCategory =
    report.categories.find((category) => category.id === activeCategoryId) ??
    report.categories[0]
  const activeComparisonId =
    comparisonOptions.find((option) => option.id === comparisonMetricId)?.id ??
    comparisonOptions[0]?.id ??
    ''
  const creatorIcon = getArtificialAnalysisCreatorIcon(
    entry.creator,
    entry.name
  )
  const tokenPricing =
    props.model.quota_type === 0 &&
    !isDynamicPricingModel(props.model) &&
    !props.model.auto_model
  const siteInput = tokenPricing
    ? formatPrice(props.model, 'input', 'M', false, 1, 1, props.selectedGroup)
    : undefined
  const siteOutput = tokenPricing
    ? formatPrice(props.model, 'output', 'M', false, 1, 1, props.selectedGroup)
    : undefined
  const percentile = props.percentile ?? '50'
  const throughput = percentileValue(
    props.localMetrics,
    'throughput_tps',
    percentile
  )
  const ttft = percentileValue(props.localMetrics, 'ttft_ms', percentile)
  const siteSpeed =
    throughput > 0
      ? `${formatThroughput(throughput)} · P${percentile}`
      : undefined
  const siteTTFT =
    ttft > 0 ? `${formatLatency(ttft)} · P${percentile}` : undefined
  const contextRows =
    report.categories.find((category) => category.id === 'context')?.rows ?? []

  return (
    <section
      aria-label={t('Artificial Analysis')}
      className='bg-card/60 space-y-4 rounded-xl border p-4 shadow-sm'
    >
      <div className='flex flex-wrap items-start justify-between gap-2'>
        <div className='flex items-center gap-2'>
          <span className='shrink-0' aria-hidden='true'>
            {getLobeIcon(`${creatorIcon}.Avatar`, 28)}
          </span>
          <div>
            <h3 className='text-sm font-semibold'>
              {t('Artificial Analysis')}
            </h3>
            <p className='text-muted-foreground text-xs'>
              {[entry.creator, entry.name].filter(Boolean).join(' · ')}
              {entry.updated_at
                ? ` · ${t('Updated')} ${formatTimestampRelative(entry.updated_at)}`
                : ''}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px]'>
              {t(
                'Official API prices and performance from Artificial Analysis. Site prices and local measurements are labeled separately.'
              )}
            </p>
          </div>
        </div>
        <a
          className='text-primary inline-flex items-center gap-1 text-xs hover:underline'
          href={`https://artificialanalysis.ai/models/${encodeURIComponent(modelSlug)}`}
          target='_blank'
          rel='noreferrer noopener'
        >
          {t('View on Artificial Analysis')}
          <ExternalLink className='h-3 w-3' aria-hidden='true' />
        </a>
      </div>

      {!report.hasData ? (
        <p className='text-muted-foreground text-xs'>
          {t('No benchmark metrics are available for this model yet.')}
        </p>
      ) : (
        <>
          {report.scoreHighlights.length > 0 && (
            <div className='space-y-2'>
              <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                {t('Index scores')}
              </h4>
              <div className='grid grid-cols-2 gap-x-6 rounded-lg border px-4 sm:grid-cols-4'>
                {report.scoreHighlights.map((item) => (
                  <HighlightCard
                    key={item.key}
                    item={item}
                    hint={
                      item.labelKey === 'Intelligence Index'
                        ? rankHint
                        : undefined
                    }
                  />
                ))}
              </div>
            </div>
          )}

          {report.efficiencyHighlights.length > 0 && (
            <div className='space-y-2'>
              <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                {t('Price & speed')}
              </h4>
              <div className='grid grid-cols-1 gap-x-6 rounded-lg border px-4 sm:grid-cols-2 xl:grid-cols-4'>
                {report.efficiencyHighlights.map((item) => {
                  let siteValue: string | undefined
                  if (item.labelKey === 'Input price (per 1M tokens)') {
                    siteValue = siteInput
                  }
                  if (item.labelKey === 'Output price (per 1M tokens)') {
                    siteValue = siteOutput
                  }
                  if (item.kind === 'speed') siteValue = siteSpeed
                  if (item.labelKey === 'Time to first token') {
                    siteValue = siteTTFT
                  }
                  return (
                    <HighlightCard
                      key={item.key}
                      item={item}
                      siteName={siteName}
                      siteValue={siteValue}
                    />
                  )
                })}
              </div>
            </div>
          )}
          {props.localMetrics &&
            (!report.efficiencyHighlights.some(
              (item) => item.kind === 'speed'
            ) ||
              !report.efficiencyHighlights.some(
                (item) => item.labelKey === 'Time to first token'
              )) && (
              <div className='bg-muted/20 rounded-lg border p-3 text-xs'>
                <h4 className='mb-1 font-semibold'>
                  {siteName} ({t('Local measurements')}) · P{percentile}
                </h4>
                <p>
                  {t('Throughput')}: {formatThroughput(throughput)} ·{' '}
                  {t('Time to first token')}: {formatLatency(ttft)}
                </p>
              </div>
            )}

          {contextRows.length > 0 && (
            <section
              aria-label={t('Context & capabilities')}
              className='grid grid-cols-2 gap-2 sm:grid-cols-3'
            >
              {contextRows
                .filter((row) => row.definitionId !== 'context_window')
                .map((row) => (
                  <div
                    key={row.key}
                    className='bg-background/60 rounded-lg border p-2.5'
                  >
                    <div className='text-muted-foreground text-[11px]'>
                      {t(row.labelKey)}
                    </div>
                    <div className='font-mono text-sm tabular-nums'>
                      {formatMetricValue(row.value, row.key, {
                        t,
                        locale,
                        kind: row.kind,
                      })}
                    </div>
                  </div>
                ))}
            </section>
          )}

          {(overviewRows.length > 0 || radar) && (
            <div className='grid gap-4 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]'>
              {overviewRows.length > 0 && (
                <div className='space-y-2'>
                  <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                    {t('Benchmark overview')}
                  </h4>
                  <BenchmarkBars
                    rows={overviewRows}
                    limit={12}
                    label={t('Benchmark overview chart')}
                  />
                </div>
              )}
              {radar && (
                <div className='space-y-2'>
                  <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                    {t('Capability profile')}
                  </h4>
                  <div className='rounded-lg border p-3'>
                    <CapabilityRadarChart radar={radar} />
                  </div>
                </div>
              )}
            </div>
          )}

          <div className='space-y-2'>
            <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
              {t('Compare with other models')}
            </h4>
            {comparisonOptions.length > 0 && activeComparisonId ? (
              <ModelComparisonChart
                options={comparisonOptions}
                selectedId={activeComparisonId}
                onSelect={setComparisonMetricId}
                siteName={siteName}
                siteValues={{
                  input_price: siteInput,
                  output_price: siteOutput,
                  output_speed: siteSpeed,
                  time_to_first_token: siteTTFT,
                }}
              />
            ) : (
              <p className='text-muted-foreground rounded-lg border p-3 text-xs'>
                {t('No comparison models are available for this model yet.')}
              </p>
            )}
          </div>

          <div className='space-y-2'>
            <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
              {t('Benchmarks by category')}
            </h4>
            <div
              className='flex flex-wrap gap-1.5'
              role='group'
              aria-label={t('Benchmark categories')}
            >
              {report.categories.map((category) => {
                const selected = category.id === activeCategory?.id
                return (
                  <button
                    key={category.id}
                    type='button'
                    aria-pressed={selected}
                    onClick={() => {
                      setActiveCategoryId(category.id)
                      setShowAllRows(false)
                    }}
                    className={cn(
                      'rounded-md border px-2 py-1 text-[11px] transition-colors',
                      selected
                        ? 'border-primary/50 bg-primary/10 text-foreground font-medium'
                        : 'text-muted-foreground hover:bg-muted/60'
                    )}
                  >
                    {t(category.titleKey)}
                    <span className='text-muted-foreground ml-1'>
                      ({category.rows.length})
                    </span>
                  </button>
                )
              })}
            </div>
            {activeCategory && (
              <div className='overflow-x-auto rounded-lg border'>
                <table className='w-full text-xs'>
                  <caption className='sr-only'>
                    {t(activeCategory.titleKey)}
                  </caption>
                  <thead className='bg-muted/40 text-muted-foreground border-b text-left'>
                    <tr>
                      <th className='p-2 font-medium'>{t('Metric')}</th>
                      <th className='p-2 text-right font-medium'>
                        {t('Value')}
                      </th>
                    </tr>
                  </thead>
                  <tbody className='divide-border/40 divide-y'>
                    {(showAllRows
                      ? activeCategory.rows
                      : activeCategory.rows.slice(0, 12)
                    ).map((row) => (
                      <tr key={row.key}>
                        <td className='text-muted-foreground p-2'>
                          {t(row.labelKey)}
                        </td>
                        <td className='text-foreground p-2 text-right font-mono tabular-nums'>
                          {formatMetricValue(row.value, row.key, {
                            t,
                            locale,
                            kind: row.kind,
                          })}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {activeCategory && activeCategory.rows.length > 12 && (
              <button
                type='button'
                className='text-primary text-xs hover:underline'
                onClick={() => setShowAllRows((previous) => !previous)}
              >
                {showAllRows ? t('Show fewer metrics') : t('Show all metrics')}
              </button>
            )}
          </div>
        </>
      )}
    </section>
  )
}
