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
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import {
  formatMetricValue,
  type ArtificialAnalysisComparisonOption,
  type ArtificialAnalysisRadar,
  type MetricRow,
} from '../lib/artificial-analysis'

export function BenchmarkBars(props: {
  rows: MetricRow[]
  limit?: number
  label: string
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const numeric = props.rows.filter(
    (row): row is MetricRow & { value: number } =>
      typeof row.value === 'number' && Number.isFinite(row.value)
  )
  const maxNumeric = numeric.reduce(
    (max, row) => Math.max(max, Math.abs(row.value)),
    0
  )
  if (numeric.length === 0) return null
  const limit = props.limit ?? 12
  return (
    <div className='space-y-4' aria-label={props.label}>
      {numeric.slice(0, limit).map((row) => (
        <div
          key={row.key}
          className='grid grid-cols-[minmax(0,1fr)_auto] items-center gap-4 text-xs'
        >
          <div className='min-w-0'>
            <div className='text-foreground wrap-anywhere'>
              {t(row.labelKey)}
            </div>
            <div className='bg-muted/70 mt-2 h-2 overflow-hidden rounded-sm'>
              <div
                className='h-full rounded-sm bg-emerald-500'
                style={{
                  width: `${
                    maxNumeric > 0
                      ? Math.max(
                          0,
                          Math.round((Math.abs(row.value) / maxNumeric) * 100)
                        )
                      : 0
                  }%`,
                }}
              />
            </div>
          </div>
          <span className='text-foreground font-mono tabular-nums'>
            {formatMetricValue(row.value, row.key, {
              t,
              locale,
              kind: row.kind,
            })}
          </span>
        </div>
      ))}
    </div>
  )
}

export function ModelComparisonChart(props: {
  options: ArtificialAnalysisComparisonOption[]
  selectedId: string
  onSelect: (id: string) => void
  siteName: string
  siteValues: Record<string, string | undefined>
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const active =
    props.options.find((option) => option.id === props.selectedId) ??
    props.options[0]
  if (!active) return null
  const maxValue = active.rows.reduce(
    (max, row) => Math.max(max, Math.abs(row.value)),
    0
  )
  return (
    <div className='max-w-full min-w-0 space-y-5'>
      <div
        className='bg-muted/70 flex max-w-full min-w-0 flex-wrap gap-1 rounded-2xl p-1'
        role='group'
        aria-label={t('Comparison metric')}
      >
        {props.options.map((option) => {
          const selected = option.id === active.id
          return (
            <button
              key={option.id}
              type='button'
              aria-pressed={selected}
              onClick={() => props.onSelect(option.id)}
              className={cn(
                'focus-visible:ring-ring min-w-0 max-w-full rounded-xl px-3 py-2 text-xs whitespace-normal wrap-anywhere transition-colors outline-none focus-visible:ring-2',
                selected
                  ? 'bg-foreground text-background font-medium shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              {t(option.labelKey)}
            </button>
          )
        })}
      </div>
      <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-[11px]'>
        <span>{t(active.labelKey)}</span>
        <span>
          {active.lowerIsBetter ? t('Lower is better') : t('Higher is better')}
        </span>
      </div>
      <div
        className='focus-visible:ring-ring w-full max-w-full min-w-0 overflow-x-auto overscroll-x-contain rounded-lg pb-2 outline-none focus-visible:ring-2'
        tabIndex={0}
        role='region'
        aria-label={t('Scrollable model comparison')}
      >
        <ul
          className='grid min-w-full gap-3'
          style={{
            gridTemplateColumns: `repeat(${active.rows.length}, minmax(7rem, 1fr))`,
          }}
          aria-label={t('Model comparison chart')}
        >
          {active.rows.map((row) => {
            const width =
              maxValue > 0
                ? Math.round((Math.abs(row.value) / maxValue) * 100)
                : 0
            const siteValue = row.isCurrent
              ? props.siteValues[active.id]
              : undefined
            return (
              <li
                key={row.id}
                className={cn(
                  'flex min-w-0 flex-col rounded-lg px-2 pb-3 text-center text-[11px]',
                  row.isCurrent ? 'bg-emerald-500/5' : ''
                )}
              >
                <div className='relative mb-3 flex h-48 w-full flex-col justify-end border-b border-dashed pt-6'>
                  <div
                    className='absolute inset-x-0 top-0 border-t border-dashed'
                    aria-hidden='true'
                  />
                  <div
                    className='absolute inset-x-0 top-1/2 border-t border-dashed'
                    aria-hidden='true'
                  />
                  <span className='text-foreground relative z-10 mb-2 font-mono text-sm font-semibold tabular-nums'>
                    {formatMetricValue(row.value, active.id, {
                      t,
                      locale,
                      kind: active.kind,
                    })}
                  </span>
                  <div
                    className={cn(
                      'relative mx-auto w-full max-w-16 rounded-t-sm',
                      row.isCurrent ? 'bg-emerald-500' : 'bg-foreground/75'
                    )}
                    style={{ height: `${width}%` }}
                    aria-hidden='true'
                  />
                </div>
                <div className='flex min-h-16 w-full min-w-0 flex-col items-center gap-1.5'>
                  <span className='shrink-0' aria-hidden='true'>
                    {getLobeIcon(`${row.iconName}.Avatar`, 18)}
                  </span>
                  <div className='flex min-w-0 flex-col items-center gap-1'>
                    <span
                      className='text-foreground line-clamp-2 font-medium wrap-anywhere'
                      title={
                        row.creator ? `${row.name} · ${row.creator}` : row.name
                      }
                    >
                      {row.name}
                    </span>
                    {row.isCurrent && (
                      <span className='rounded-full bg-emerald-500/10 px-2 py-0.5 text-[9px] font-medium text-emerald-700 dark:text-emerald-300'>
                        {t('This model')}
                      </span>
                    )}
                  </div>
                </div>
                <div className='mt-2'>
                  {['price', 'speed', 'latency'].includes(active.kind) && (
                    <span className='text-muted-foreground'>
                      ({t('Official API')})
                    </span>
                  )}
                  {siteValue && (
                    <div className='text-muted-foreground mt-1 max-w-40 text-[10px] wrap-anywhere'>
                      {siteValue} · {props.siteName} ({t('this site')})
                    </div>
                  )}
                </div>
              </li>
            )
          })}
        </ul>
      </div>
    </div>
  )
}

function clampRadarValue(value: number): number {
  if (!Number.isFinite(value)) return 0
  return Math.min(100, Math.max(0, value))
}

export function CapabilityRadarChart(props: {
  radar: ArtificialAnalysisRadar
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.language)
  const width = 400
  const height = 280
  const cx = 200
  const cy = 128
  const radius = 80
  const axes = props.radar.axes
  const pointAt = (index: number, value: number, scale = 1) => {
    const angle = -Math.PI / 2 + (index * 2 * Math.PI) / axes.length
    const distance = radius * scale * (clampRadarValue(value) / 100)
    return [cx + Math.cos(angle) * distance, cy + Math.sin(angle) * distance]
  }
  const polygon = (values: number[]) =>
    values.map((value, index) => pointAt(index, value).join(',')).join(' ')
  const rings = [0.25, 0.5, 0.75, 1].map((scale) =>
    axes
      .map((_, index) => {
        const angle = -Math.PI / 2 + (index * 2 * Math.PI) / axes.length
        const x = cx + Math.cos(angle) * radius * scale
        const y = cy + Math.sin(angle) * radius * scale
        return `${x},${y}`
      })
      .join(' ')
  )
  const modelPolygon = polygon(axes.map((axis) => axis.modelValue))
  const comparisonValues = axes.map((axis) => axis.comparisonMedian)
  const hasFullComparison = comparisonValues.every(
    (value): value is number => typeof value === 'number'
  )
  const comparisonPolygon = hasFullComparison ? polygon(comparisonValues) : null

  return (
    <div className='space-y-2'>
      <div
        className='mx-auto w-full max-w-[420px]'
        role='img'
        aria-label={t('Capability profile radar chart')}
      >
        <svg
          viewBox={`0 0 ${width} ${height}`}
          className='h-auto w-full overflow-visible'
          aria-hidden='true'
        >
          {rings.map((points) => (
            <polygon
              key={points}
              points={points}
              className='stroke-border fill-none'
              strokeWidth={1}
            />
          ))}
          {axes.map((axis, index) => {
            const [x, y] = [
              cx +
                Math.cos(-Math.PI / 2 + (index * 2 * Math.PI) / axes.length) *
                  radius,
              cy +
                Math.sin(-Math.PI / 2 + (index * 2 * Math.PI) / axes.length) *
                  radius,
            ]
            return (
              <line
                key={axis.id}
                x1={cx}
                y1={cy}
                x2={x}
                y2={y}
                className='stroke-border'
                strokeWidth={1}
              />
            )
          })}
          {comparisonPolygon && (
            <polygon
              points={comparisonPolygon}
              className='fill-muted-foreground/10 stroke-muted-foreground'
              strokeWidth={1.5}
              strokeDasharray='4 3'
            />
          )}
          <polygon
            points={modelPolygon}
            className='fill-emerald-500/15 stroke-emerald-500'
            strokeWidth={2}
          />
          {axes.map((axis, index) => {
            const [x, y] = pointAt(index, axis.modelValue)
            return (
              <circle
                key={axis.id}
                cx={x}
                cy={y}
                r={3}
                className='fill-emerald-500'
              />
            )
          })}
          {axes.map((axis, index) => {
            const angle = -Math.PI / 2 + (index * 2 * Math.PI) / axes.length
            const labelRadius = radius + 22
            const x = cx + Math.cos(angle) * labelRadius
            const y = cy + Math.sin(angle) * labelRadius
            let anchor: 'start' | 'end' | 'middle' = 'middle'
            if (Math.cos(angle) > 0.3) {
              anchor = 'start'
            } else if (Math.cos(angle) < -0.3) {
              anchor = 'end'
            }
            return (
              <text
                key={axis.id}
                x={x}
                y={y}
                textAnchor={anchor}
                dominantBaseline='middle'
                className='fill-muted-foreground text-[10px]'
              >
                {t(axis.labelKey)}
              </text>
            )
          })}
        </svg>
      </div>
      <div className='flex flex-wrap items-center justify-center gap-3 text-[10px]'>
        <span className='text-muted-foreground inline-flex items-center gap-1'>
          <span
            className='size-2 rounded-full bg-emerald-500'
            aria-hidden='true'
          />
          {t('This model')}
        </span>
        {comparisonPolygon && (
          <span className='text-muted-foreground inline-flex items-center gap-1'>
            <span
              className='bg-muted-foreground size-2 rounded-full'
              aria-hidden='true'
            />
            {t('Comparison median')}
          </span>
        )}
      </div>
      <ul className='sr-only'>
        {axes.map((axis) => (
          <li key={axis.id}>
            {t(axis.labelKey)}:{' '}
            {formatMetricValue(axis.modelValue, axis.id, {
              t,
              locale,
              kind: 'score',
            })}
            {axis.comparisonMedian !== undefined
              ? `, ${t('Comparison median')}: ${formatMetricValue(
                  axis.comparisonMedian,
                  axis.id,
                  { t, locale, kind: 'score' }
                )}`
              : ''}
          </li>
        ))}
      </ul>
    </div>
  )
}
