import { useQuery } from '@tanstack/react-query'
import { BarChart3, ExternalLink } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { api } from '@/lib/api'
import { formatTimestampRelative } from '@/lib/format'

import {
  buildArtificialAnalysisSections,
  formatMetricValue,
  humanizeMetricKey,
} from '../lib/artificial-analysis'
import type { PricingModel } from '../types'

interface ArtificialAnalysisEntry {
  external_id: string
  name: string
  creator?: string
  updated_at?: number
  data?: unknown
}

export function ModelDetailsArtificialAnalysis(props: { model: PricingModel }) {
  const { t } = useTranslation()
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
  })

  const entry = entryQuery.data ?? null
  const sections = useMemo(
    () => buildArtificialAnalysisSections(entry?.data),
    [entry]
  )
  if (!entry) return null

  return (
    <section
      aria-label={t('Artificial Analysis')}
      className='bg-card/60 space-y-4 rounded-xl border p-4 shadow-sm'
    >
      <div className='flex flex-wrap items-start justify-between gap-2'>
        <div className='flex items-center gap-2'>
          <BarChart3 className='text-muted-foreground size-4' />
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
          </div>
        </div>
        <a
          className='text-primary inline-flex items-center gap-1 text-xs hover:underline'
          href={`https://artificialanalysis.ai/models/${encodeURIComponent(entry.external_id)}`}
          target='_blank'
          rel='noreferrer noopener'
        >
          {t('View on Artificial Analysis')}
          <ExternalLink className='h-3 w-3' />
        </a>
      </div>

      {sections.length === 0 ? (
        <p className='text-muted-foreground text-xs'>
          {t('No benchmark metrics are available for this model yet.')}
        </p>
      ) : (
        <div className='space-y-4'>
          {sections.map((section) => {
            const numeric = section.rows.filter(
              (row): row is { key: string; label: string; value: number } =>
                typeof row.value === 'number'
            )
            const maxNumeric = numeric.reduce(
              (max, row) => Math.max(max, Math.abs(row.value)),
              0
            )
            return (
              <div key={section.key} className='space-y-2'>
                <h4 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                  {humanizeMetricKey(section.key)}
                </h4>
                {numeric.length > 0 && (
                  <div
                    className='space-y-1.5 rounded-lg border p-3'
                    aria-label={`${humanizeMetricKey(section.key)} chart`}
                  >
                    {numeric.slice(0, 16).map((row) => (
                      <div
                        key={row.key}
                        className='grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 text-[11px]'
                      >
                        <div className='min-w-0'>
                          <div className='text-muted-foreground truncate'>
                            {row.label}
                          </div>
                          <div className='bg-muted mt-0.5 h-1.5 overflow-hidden rounded-full'>
                            <div
                              className='bg-primary h-full rounded-full'
                              style={{
                                width: `${
                                  maxNumeric > 0
                                    ? Math.max(
                                        2,
                                        Math.round(
                                          (Math.abs(row.value) / maxNumeric) *
                                            100
                                        )
                                      )
                                    : 0
                                }%`,
                              }}
                            />
                          </div>
                        </div>
                        <span className='text-foreground font-mono tabular-nums'>
                          {formatMetricValue(row.value)}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
                <div className='overflow-x-auto rounded-lg border'>
                  <table className='w-full text-xs'>
                    <thead className='bg-muted/40 text-muted-foreground border-b text-left'>
                      <tr>
                        <th className='p-2 font-medium'>{t('Metric')}</th>
                        <th className='p-2 text-right font-medium'>
                          {t('Value')}
                        </th>
                      </tr>
                    </thead>
                    <tbody className='divide-border/40 divide-y'>
                      {section.rows.map((row) => (
                        <tr key={row.key}>
                          <td className='text-muted-foreground p-2'>
                            {row.label}
                          </td>
                          <td className='text-foreground p-2 text-right font-mono tabular-nums'>
                            {formatMetricValue(row.value)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
