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

import { getLobeIcon } from '@/lib/lobe-icon'

import { formatShare, formatTokens } from '../lib/format'
import type { ModelRanking } from '../types'
import { ModelLink, VendorLink } from './entity-links'
import { GrowthText } from './growth-text'

function formatCount(value: number): string {
  return new Intl.NumberFormat(undefined, {
    notation: 'compact',
    maximumFractionDigits: 1,
  }).format(value)
}

export type RankingMetric = 'total_tokens' | 'requests' | 'avg_tokens'

type ModelLeaderboardProps = {
  rows: ModelRanking[]
  metric: RankingMetric
  /** Optional cap (rows beyond this are dropped). */
  limit?: number
}

/**
 * Two-column model leaderboard list: "rank · model
 * (with vendor below) · tokens (with growth below)" rendering. Splits
 * `rows` evenly between the two columns so the visual rhythm matches a
 * single ranked list rather than two independent lists.
 *
 * Both the model name and vendor name are clickable: model jumps to
 * `/pricing/{modelName}` and vendor jumps to `/pricing?vendor={vendor}`.
 */
export function ModelLeaderboard(props: ModelLeaderboardProps) {
  const limited = props.limit ? props.rows.slice(0, props.limit) : props.rows
  const half = Math.ceil(limited.length / 2)
  const left = limited.slice(0, half)
  const right = limited.slice(half)

  if (limited.length === 0) {
    return null
  }

  return (
    <div className='grid grid-cols-1 gap-x-8 lg:grid-cols-2'>
      <ModelList rows={left} metric={props.metric} />
      {right.length > 0 && <ModelList rows={right} metric={props.metric} />}
    </div>
  )
}

function ModelList(props: ModelLeaderboardProps) {
  const { t } = useTranslation()
  return (
    <ul className='min-w-0 divide-y'>
      {props.rows.map((row) => (
        <li
          key={row.model_name}
          className='grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 py-3'
        >
          <span className='text-muted-foreground/80 w-6 shrink-0 text-right font-mono text-xs tabular-nums'>
            {row.rank}.
          </span>
          <div className='flex min-w-0 items-center gap-2'>
            <span className='hidden shrink-0 sm:block'>
              {getLobeIcon(row.vendor_icon, 22)}
            </span>
            <div className='min-w-0'>
              <ModelLink
                modelName={row.model_name}
                className='text-foreground block font-mono text-sm font-medium wrap-anywhere'
              >
                {row.display_name || row.model_name}
              </ModelLink>
              <p className='text-muted-foreground text-xs wrap-anywhere'>
                <VendorLink vendor={row.vendor}>{row.vendor}</VendorLink>
              </p>
            </div>
          </div>
          <div className='text-right text-xs tabular-nums'>
            <div className='font-mono text-sm font-semibold'>
              {props.metric === 'requests'
                ? formatCount(row.requests)
                : formatTokens(row[props.metric])}
            </div>
            {row.previous_rank == null ? (
              <span className='text-primary'>{t('New')}</span>
            ) : (
              <GrowthText value={row.growth_pct} />
            )}
          </div>
          <div className='text-muted-foreground col-span-2 col-start-2 flex flex-wrap gap-x-3 gap-y-1 text-[11px] tabular-nums'>
            <span>
              {formatTokens(row.total_tokens)} {t('tokens')}
            </span>
            <span>
              {t('{{requests}} requests', {
                requests: formatCount(row.requests),
              })}
            </span>
            {row.requests > 0 && (
              <span>
                {formatTokens(row.avg_tokens)} {t('avg/request')}
              </span>
            )}
            <span className='ml-auto'>
              {t('Share')}{' '}
              <strong className='text-foreground'>
                {formatShare(row.share)}
              </strong>
            </span>
            <div
              aria-hidden
              className='bg-muted h-1 w-full overflow-hidden rounded-full'
            >
              <div
                className='bg-primary/75 h-full rounded-full'
                style={{
                  width: `${Math.min(100, Math.max(0, row.share * 100))}%`,
                }}
              />
            </div>
          </div>
        </li>
      ))}
    </ul>
  )
}
