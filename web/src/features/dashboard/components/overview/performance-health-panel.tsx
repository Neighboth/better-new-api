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
  ChevronLeft,
  ChevronRight,
  Gauge,
  HeartPulse,
  Search,
  Timer,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { IconBadge, type IconBadgeTone } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { getPerfMetricsSummary } from '@/features/performance-metrics/api'
import {
  formatLatency,
  formatThroughput,
  formatUptimePct,
  getSuccessRateDotClass,
  getSuccessRateTextClass,
} from '@/features/performance-metrics/lib/format'
import type { PerfModelSummary } from '@/features/performance-metrics/types'
import { cn } from '@/lib/utils'

const PERFORMANCE_WINDOW_HOURS = 24
const TOP_MODEL_LIMIT = 6
const MODAL_PAGE_SIZE = 12

type WeightedMetric = 'avg_latency_ms' | 'avg_tps' | 'success_rate'

function simpleAverage(
  rows: PerfModelSummary[],
  metric: WeightedMetric,
  isValid: (value: number) => boolean
): number {
  let total = 0
  let count = 0
  for (const row of rows) {
    const value = Number(row[metric])
    if (!isValid(value)) continue
    total += value
    count++
  }
  return count > 0 ? total / count : Number.NaN
}

export function PerformanceHealthPanel() {
  const { t } = useTranslation()
  const [allModelsOpen, setAllModelsOpen] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [page, setPage] = useState(1)

  const metricsQuery = useQuery({
    queryKey: ['perf-metrics-summary', PERFORMANCE_WINDOW_HOURS],
    queryFn: () => getPerfMetricsSummary(PERFORMANCE_WINDOW_HOURS),
    staleTime: 60 * 1000,
    retry: false,
  })

  const models = useMemo(
    () => metricsQuery.data?.data.models ?? [],
    [metricsQuery.data]
  )

  const summary = useMemo(() => {
    return {
      avgLatencyMs: Math.round(
        simpleAverage(
          models,
          'avg_latency_ms',
          (v) => Number.isFinite(v) && v > 0
        )
      ),
      avgTps: simpleAverage(
        models,
        'avg_tps',
        (v) => Number.isFinite(v) && v > 0
      ),
      successRate: simpleAverage(models, 'success_rate', Number.isFinite),
    }
  }, [models])

  const topModels = useMemo(() => models.slice(0, TOP_MODEL_LIMIT), [models])

  const filteredModels = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return models
    return models.filter(
      (item) =>
        item.model_name.toLowerCase().includes(q) ||
        (item.display_name && item.display_name.toLowerCase().includes(q))
    )
  }, [models, searchQuery])

  const totalPages = Math.max(1, Math.ceil(filteredModels.length / MODAL_PAGE_SIZE))
  const safePage = Math.min(page, totalPages)
  const paginatedModels = useMemo(() => {
    const start = (safePage - 1) * MODAL_PAGE_SIZE
    return filteredModels.slice(start, start + MODAL_PAGE_SIZE)
  }, [filteredModels, safePage])

  const loading = metricsQuery.isLoading
  const hasData = models.length > 0

  return (
    <>
      <section className='bg-card h-full overflow-hidden rounded-2xl border shadow-xs'>
        <div className='flex items-center gap-2 border-b px-4 py-3 sm:px-5'>
          <IconBadge tone='success' size='sm'>
            <HeartPulse />
          </IconBadge>
          <h3 className='text-sm font-semibold'>{t('Performance health')}</h3>
          <span className='text-muted-foreground ml-auto text-xs'>
            {t('Performance metrics for the last 24 hours')}
          </span>
        </div>

        <div className='space-y-3 p-4 sm:p-5'>
          <div className='grid grid-cols-3 gap-2'>
            <MetricCell
              icon={HeartPulse}
              label={t('Success rate')}
              value={formatUptimePct(summary.successRate)}
              loading={loading}
              valueClassName={getSuccessRateTextClass(summary.successRate)}
              tone='success'
            />
            <MetricCell
              icon={Timer}
              label={t('Average latency')}
              value={formatLatency(summary.avgLatencyMs)}
              loading={loading}
              tone='warning'
            />
            <MetricCell
              icon={Gauge}
              label={t('Throughput')}
              value={formatThroughput(summary.avgTps)}
              loading={loading}
              tone='info'
            />
          </div>

          {loading ? (
            <div className='space-y-1'>
              {['success', 'latency', 'throughput'].map((key) => (
                <Skeleton key={key} className='h-5 w-full rounded' />
              ))}
            </div>
          ) : (
            hasData && (
              <div>
                <span className='text-muted-foreground mb-1.5 block text-[11px] font-medium'>
                  {t('Top models by traffic')}
                </span>
                <div className='grid grid-cols-1 gap-1.5 sm:grid-cols-2'>
                  {topModels.map((model) => (
                    <div
                      key={model.model_name}
                      className='bg-muted/30 flex items-center justify-between gap-2 rounded-lg border border-border/50 px-2.5 py-1.5'
                    >
                      <span
                        className={cn(
                          'min-w-0 flex-1 truncate text-[11px]',
                          model.display_name ? 'font-medium' : 'font-mono'
                        )}
                        title={
                          model.display_name
                            ? `${model.display_name} (${model.model_name})`
                            : model.model_name
                        }
                      >
                        {model.display_name || model.model_name}
                      </span>
                      <span className='inline-flex shrink-0 items-center gap-1'>
                        <span
                          className={cn(
                            'size-1.5 rounded-full',
                            getSuccessRateDotClass(model.success_rate)
                          )}
                          aria-hidden='true'
                        />
                        <span
                          className={cn(
                            'font-mono text-[11px] font-semibold tabular-nums',
                            getSuccessRateTextClass(model.success_rate)
                          )}
                        >
                          {formatUptimePct(model.success_rate)}
                        </span>
                      </span>
                    </div>
                  ))}
                  <button
                    type='button'
                    onClick={() => {
                      setSearchQuery('')
                      setPage(1)
                      setAllModelsOpen(true)
                    }}
                    className='bg-muted/30 hover:bg-muted/60 flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border border-border/50 px-2.5 py-1.5 text-left transition-colors'
                  >
                    <span className='min-w-0 flex-1 truncate text-[11px] font-medium'>
                      {t('Other models')}
                    </span>
                    <span className='text-muted-foreground inline-flex shrink-0 items-center gap-1 font-mono text-[11px] font-semibold tabular-nums'>
                      <span>{models.length}</span>
                      <ChevronRight className='size-3.5' />
                    </span>
                  </button>
                </div>
              </div>
            )
          )}
        </div>
      </section>

      <Dialog
        open={allModelsOpen}
        onOpenChange={setAllModelsOpen}
        title={t('All models uptime')}
        description={t('Performance metrics for the last 24 hours')}
        contentClassName='sm:max-w-2xl'
      >
        <div className='space-y-3'>
          <div className='relative'>
            <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2' />
            <Input
              value={searchQuery}
              onChange={(e) => {
                setSearchQuery(e.target.value)
                setPage(1)
              }}
              placeholder={t('Search models...')}
              className='pl-9'
            />
          </div>

          {paginatedModels.length === 0 ? (
            <p className='text-muted-foreground py-8 text-center text-sm'>
              {t('No matching models found')}
            </p>
          ) : (
            <div className='space-y-1.5'>
              {paginatedModels.map((model) => (
                <div
                  key={model.model_name}
                  className='bg-muted/30 flex items-center justify-between gap-3 rounded-lg border border-border/50 px-3 py-2'
                >
                  <div className='min-w-0 flex-1'>
                    <div
                      className={cn(
                        'truncate text-xs',
                        model.display_name ? 'font-medium' : 'font-mono'
                      )}
                    >
                      {model.display_name || model.model_name}
                    </div>
                    {model.display_name &&
                      model.display_name !== model.model_name && (
                        <div className='text-muted-foreground truncate font-mono text-[11px]'>
                          {model.model_name}
                        </div>
                      )}
                  </div>
                  <div className='flex shrink-0 items-center gap-3 text-xs'>
                    <span className='text-muted-foreground hidden font-mono tabular-nums sm:inline'>
                      {formatLatency(model.avg_latency_ms)}
                    </span>
                    <span className='text-muted-foreground hidden font-mono tabular-nums md:inline'>
                      {formatThroughput(model.avg_tps)}
                    </span>
                    <span className='inline-flex items-center gap-1.5'>
                      <span
                        className={cn(
                          'size-2 rounded-full',
                          getSuccessRateDotClass(model.success_rate)
                        )}
                        aria-hidden='true'
                      />
                      <span
                        className={cn(
                          'font-mono font-semibold tabular-nums',
                          getSuccessRateTextClass(model.success_rate)
                        )}
                      >
                        {formatUptimePct(model.success_rate)}
                      </span>
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}

          {filteredModels.length > MODAL_PAGE_SIZE && (
            <div className='flex items-center justify-between border-t pt-3'>
              <span className='text-muted-foreground text-xs'>
                {t('Showing {{count}} models', {
                  count: filteredModels.length,
                })}
              </span>
              <div className='flex items-center gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={safePage <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='size-4' />
                  {t('Previous')}
                </Button>
                <span className='text-muted-foreground font-mono text-xs tabular-nums'>
                  {safePage} / {totalPages}
                </span>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={safePage >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  {t('Next')}
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            </div>
          )}
        </div>
      </Dialog>
    </>
  )
}

function MetricCell(props: {
  icon: React.ComponentType<{ className?: string }>
  label: string
  value: string
  loading: boolean
  valueClassName?: string
  tone: IconBadgeTone
}) {
  const Icon = props.icon
  return (
    <div className='bg-muted/40 rounded-xl px-3 py-2.5'>
      <div className='text-muted-foreground flex items-center gap-1.5 text-[11px] font-medium'>
        <IconBadge tone={props.tone} size='xs'>
          <Icon />
        </IconBadge>
        <span className='truncate'>{props.label}</span>
      </div>
      {props.loading ? (
        <Skeleton className='mt-1.5 h-5 w-16' />
      ) : (
        <div
          className={cn(
            'mt-1.5 font-mono text-sm font-semibold tabular-nums',
            props.valueClassName
          )}
        >
          {props.value}
        </div>
      )}
    </div>
  )
}
