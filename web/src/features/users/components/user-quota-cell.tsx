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

import { StatusBadge } from '@/components/status-badge'
import { Progress } from '@/components/ui/progress'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

type UserQuotaCellProps = {
  used: number
  remaining: number
  referralRemaining?: number
  referralUsed?: number
}

function getQuotaProgressColor(percentage: number): string {
  if (percentage <= 10) return '[&_[data-slot=progress-indicator]]:bg-rose-500'
  if (percentage <= 30) return '[&_[data-slot=progress-indicator]]:bg-amber-500'
  return '[&_[data-slot=progress-indicator]]:bg-emerald-500'
}

export function UserQuotaCell(props: UserQuotaCellProps) {
  const { t } = useTranslation()
  const total = props.used + props.remaining
  const refRemain = props.referralRemaining ?? 0
  const refUsed = props.referralUsed ?? 0
  const refTotal = refRemain + refUsed
  const percentage = total > 0 ? (props.remaining / total) * 100 : 0
  const formattedRemaining = formatQuota(props.remaining)
  const formattedTotal = formatQuota(total)

  if (total === 0 && refTotal > 0) {
    const refPct = refTotal > 0 ? (refRemain / refTotal) * 100 : 0
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <div className='w-full min-w-0 cursor-help space-y-1.5 overflow-hidden' />
          }
        >
          <div className='grid min-w-0 grid-cols-2 gap-x-4 text-xs'>
            <span className='min-w-0 truncate font-medium tabular-nums text-violet-600 dark:text-violet-400'>
              {formatQuota(refRemain)}
            </span>
            <span className='text-muted-foreground min-w-0 truncate text-right tabular-nums'>
              {formatQuota(refTotal)} ({t('Referral')})
            </span>
          </div>
          <Progress
            value={refPct}
            className='h-1.5 [&_[data-slot=progress-indicator]]:bg-violet-500'
          />
        </TooltipTrigger>
        <TooltipContent>
          <div className='space-y-1 text-xs'>
            <div>
              {t('Referral Used:')} {formatQuota(refUsed)}
            </div>
            <div>
              {t('Referral Remaining:')} {formatQuota(refRemain)}
            </div>
            <div>
              {t('Paid Quota:')} {formatQuota(0)}
            </div>
          </div>
        </TooltipContent>
      </Tooltip>
    )
  }

  if (total === 0) {
    return (
      <StatusBadge
        label={t('No Quota')}
        variant='neutral'
        copyable={false}
        className='-ml-1.5'
      />
    )
  }

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <div className='w-full min-w-0 cursor-help space-y-1.5 overflow-hidden' />
        }
      >
        <div className='grid min-w-0 grid-cols-2 gap-x-4 text-xs'>
          <span className='min-w-0 truncate font-medium tabular-nums'>
            {formattedRemaining}
          </span>
          <span className='text-muted-foreground min-w-0 truncate text-right tabular-nums'>
            {formattedTotal}
          </span>
        </div>
        <Progress
          value={percentage}
          className={cn('h-1.5', getQuotaProgressColor(percentage))}
        />
      </TooltipTrigger>
      <TooltipContent>
        <div className='space-y-1 text-xs'>
          <div>
            {t('Used:')} {formatQuota(props.used)}
          </div>
          <div>
            {t('Remaining:')} {formattedRemaining}
          </div>
          <div>
            {t('Total:')} {formattedTotal}
          </div>
          <div>
            {t('Percentage:')} {percentage.toFixed(1)}%
          </div>
          {refTotal > 0 && (
            <div>
              {t('Referral Balance:')} {formatQuota(refRemain)} /{' '}
              {formatQuota(refTotal)}
            </div>
          )}
        </div>
      </TooltipContent>
    </Tooltip>
  )
}
