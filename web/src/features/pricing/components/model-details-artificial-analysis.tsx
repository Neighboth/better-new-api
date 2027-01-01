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
import {
  AlertTriangle,
  CircleDollarSign,
  Clock3,
  ExternalLink,
  Gauge,
  GraduationCap,
  RefreshCw,
} from 'lucide-react'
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
import {
  getDynamicPricingSummary,
  isDynamicPricingModel,
} from '../lib/dynamic-price'
import { getDisplayGroupRatio } from '../lib/model-helpers'
import {
  percentileValue,
  type Percentile,
  type TelemetryStats,
} from '../lib/model-telemetry'
import { formatPrice, formatRequestPrice } from '../lib/price'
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
  let Icon = GraduationCap
  if (props.item.kind === 'price') Icon = CircleDollarSign
  if (props.item.kind === 'speed') Icon = Gauge
  if (props.item.kind === 'latency') Icon = Clock3
  return (
    <div
      role='group'
      aria-label={t(props.item.labelKey)}
      className='bg-card relative flex min-h-48 min-w-0 flex-col rounded-xl p-4 sm:min-h-52'
    >
      <div className='bg-muted/80 text-foreground w-fit max-w-full rounded-full px-2.5 py-1 text-xs leading-4 wrap-anywhere'>
        {t(props.item.labelKey)}
        {official ? ` (${t('Official API')})` : ''}
      </div>
      <div
        className='flex min-h-16 flex-1 items-center justify-center py-4'
        aria-hidden='true'
      >
        <Icon
          className={cn(
            'size-7 stroke-[1.5]',
            official
              ? 'text-amber-600 dark:text-amber-400'
              : 'text-emerald-600 dark:text-emerald-400'
          )}
        />
      </div>
      <div
        className={cn(
          'text-3xl leading-none tracking-tight tabular-nums sm:text-4xl',
          official
            ? 'text-amber-600 dark:text-amber-400'
            : 'text-emerald-600 dark:text-emerald-400'
        )}
      >
        {formatMetricValue(props.item.value, props.item.key, {
          t,
          locale,
          kind: props.item.kind,
        })}
      </div>
      {props.siteValue && (
        <div className='text-muted-foreground mt-3 border-t pt-2 text-[11px] leading-relaxed wrap-anywhere'>
          <span className='text-foreground font-mono font-medium tabular-nums'>
            {props.siteValue}
          </span>{' '}
          {props.siteName} ({t('this site')})
        </div>
      )}
      {props.hint && (
        <div className='text-muted-foreground mt-2 text-[11px] tabular-nums'>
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
  const dynamicPricing = !props.model.auto_model
    ? getDynamicPricingSummary(props.model, {
        tokenUnit: 'M',
        groupRatioMultiplier: getDisplayGroupRatio(
          props.model,
          props.selectedGroup
        ),
      })
    : null
  const dynamicInput = dynamicPricing?.primaryEntries.find(
    (item) => item.field === 'inputPrice'
  )?.formatted
  const dynamicOutput = dynamicPricing?.primaryEntries.find(
    (item) => item.field === 'outputPrice'
  )?.formatted
  const tierSuffix =
    dynamicPricing && dynamicPricing.tierCount > 1
      ? ` · ${t('First pricing tier')}`
      : ''
  let siteInput: string | undefined
  let siteOutput: string | undefined
  if (tokenPricing) {
    siteInput = formatPrice(
      props.model,
      'input',
      'M',
      false,
      1,
      1,
      props.selectedGroup
    )
    siteOutput = formatPrice(
      props.model,
      'output',
      'M',
      false,
      1,
      1,
      props.selectedGroup
    )
  }
  if (
    props.model.quota_type === 1 &&
    !isDynamicPricingModel(props.model) &&
    !props.model.auto_model
  ) {
    const requestPrice = `${formatRequestPrice(props.model, false, 1, 1, props.selectedGroup)} · ${t('Per request')}`
    siteInput = requestPrice
    siteOutput = requestPrice
  }
  if (dynamicInput) siteInput = dynamicInput + tierSuffix
  if (dynamicOutput) siteOutput = dynamicOutput + tierSuffix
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
      className='dark:bg-muted/30 min-w-0 space-y-8 rounded-2xl bg-[#f1f2f4] p-4 sm:space-y-10 sm:p-6'
    >
      <header className='flex flex-wrap items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-3'>
          <span
            className='bg-card mt-1 flex size-11 shrink-0 items-center justify-center rounded-xl'
            aria-hidden='true'
          >
            {getLobeIcon(`${creatorIcon}.Avatar`, 28)}
          </span>
          <div className='min-w-0'>
            <h3 className='font-serif text-2xl leading-tight tracking-tight sm:text-3xl'>
              {t('Artificial Analysis')}
            </h3>
            <p className='mt-2 text-sm leading-relaxed wrap-anywhere'>
              <span className='font-medium'>{entry.name}</span>
              {entry.creator ? ` · ${entry.creator}` : ''}
              {entry.updated_at
                ? ` · ${t('Updated')} ${formatTimestampRelative(entry.updated_at)}`
                : ''}
            </p>
          </div>
        </div>
        <a
          className='bg-card hover:bg-card/80 focus-visible:ring-ring inline-flex shrink-0 items-center gap-2 rounded-lg border border-black/5 px-3 py-2 text-xs font-medium outline-none focus-visible:ring-2 dark:border-white/10'
          href={`https://artificialanalysis.ai/models/${encodeURIComponent(modelSlug)}`}
          target='_blank'
          rel='noreferrer noopener'
        >
          {t('View on Artificial Analysis')}
          <ExternalLink className='h-3 w-3' aria-hidden='true' />
        </a>
      </header>

      {!report.hasData ? (
        <p className='text-muted-foreground text-xs'>
          {t('No benchmark metrics are available for this model yet.')}
        </p>
      ) : (
        <>
          {report.scoreHighlights.length > 0 && (
            <div className='space-y-4'>
              <h4 className='text-sm font-semibold'>{t('Index scores')}</h4>
              <div className='grid grid-cols-1 gap-3 min-[400px]:grid-cols-2 xl:grid-cols-4'>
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
            <div className='space-y-4'>
              <h4 className='text-sm font-semibold'>{t('Price & speed')}</h4>
              <div className='grid grid-cols-1 gap-3 min-[400px]:grid-cols-2 xl:grid-cols-4'>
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
          {contextRows.length > 0 && (
            <section
              aria-label={t('Context & capabilities')}
              className='border-border/70 grid grid-cols-2 gap-x-5 gap-y-5 border-y py-5 sm:grid-cols-3'
            >
              {contextRows
                .filter((row) => row.definitionId !== 'context_window')
                .map((row) => (
                  <div key={row.key} className='min-w-0'>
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
            <div className='grid min-w-0 gap-4 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]'>
              {overviewRows.length > 0 && (
                <div className='bg-card min-w-0 space-y-5 rounded-xl p-4 sm:p-5'>
                  <h4 className='font-serif text-xl tracking-tight'>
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
                <div className='bg-card min-w-0 space-y-3 rounded-xl p-4 sm:p-5'>
                  <h4 className='font-serif text-xl tracking-tight'>
                    {t('Capability profile')}
                  </h4>
                  <div className='py-2'>
                    <CapabilityRadarChart radar={radar} />
                  </div>
                </div>
              )}
            </div>
          )}

          <div className='bg-card min-w-0 space-y-5 rounded-xl p-4 sm:p-5'>
            <h4 className='font-serif text-xl tracking-tight'>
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

          <div className='min-w-0 space-y-4'>
            <h4 className='font-serif text-xl tracking-tight'>
              {t('Benchmarks by category')}
            </h4>
            <div
              className='bg-background/70 flex w-fit max-w-full flex-wrap gap-1 rounded-2xl p-1'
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
                      'focus-visible:ring-ring rounded-xl px-3 py-2 text-xs transition-colors outline-none focus-visible:ring-2',
                      selected
                        ? 'bg-foreground text-background font-medium shadow-sm'
                        : 'text-muted-foreground hover:text-foreground'
                    )}
                  >
                    {t(category.titleKey)}
                    <span className='ml-1 opacity-60'>
                      ({category.rows.length})
                    </span>
                  </button>
                )
              })}
            </div>
            {activeCategory && (
              <div className='bg-card overflow-x-auto rounded-xl'>
                <table className='w-full text-xs sm:text-sm'>
                  <caption className='sr-only'>
                    {t(activeCategory.titleKey)}
                  </caption>
                  <thead className='text-muted-foreground border-b text-left'>
                    <tr>
                      <th className='px-4 py-3 font-medium'>{t('Metric')}</th>
                      <th className='px-4 py-3 text-right font-medium'>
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
                        <td className='text-muted-foreground px-4 py-3'>
                          {t(row.labelKey)}
                        </td>
                        <td className='text-foreground px-4 py-3 text-right font-mono tabular-nums'>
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
                className='text-foreground focus-visible:ring-ring hover:bg-muted rounded-full border px-3 py-2 text-xs font-medium outline-none focus-visible:ring-2'
                onClick={() => setShowAllRows((previous) => !previous)}
              >
                {showAllRows ? t('Show fewer metrics') : t('Show all metrics')}
              </button>
            )}
          </div>
          <footer className='text-muted-foreground flex items-start gap-2 border-t pt-4 text-[11px] leading-relaxed'>
            <span
              className='mt-1 size-1.5 shrink-0 rounded-full bg-emerald-500'
              aria-hidden='true'
            />
            {t(
              'Official API prices and performance from Artificial Analysis. Site prices and local measurements are labeled separately.'
            )}
          </footer>
        </>
      )}
    </section>
  )
}
