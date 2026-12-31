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
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { formatQuota } from '@/lib/format'

import { getReferralSummary } from '../api'
import { ReferralInviteesDialog } from './referral-invitees-dialog'

export function ReferralDetails(props: { userID: number }) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['wallet', 'referrals', props.userID],
    queryFn: getReferralSummary,
    retry: false,
  })
  const previewRef = useRef<HTMLParagraphElement>(null)
  const [overflows, setOverflows] = useState(false)
  const summary = query.data

  useLayoutEffect(() => {
    const element = previewRef.current
    if (!element) return
    const measure = () =>
      setOverflows(element.scrollHeight > element.clientHeight)
    measure()
    const observer =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(element)
    window.addEventListener('resize', measure)
    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [summary, t])

  if (query.isPending) {
    return <p role='status'>{t('Loading referral details…')}</p>
  }
  if (query.isError || !summary) {
    return (
      <div role='alert'>
        <p>{t('Referral details could not be loaded.')}</p>
        <Button
          variant='outline'
          size='sm'
          onClick={() => void query.refetch()}
          disabled={query.isFetching}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }

  // A bounded preview can omit server-side rows even when its text fits.
  const truncated = summary.invitees_total > summary.invitees_preview.length
  return (
    <div className='grid min-w-0 gap-2 text-xs lg:col-span-3'>
      <dl className='flex flex-wrap gap-x-6 gap-y-1'>
        <div className='flex gap-2'>
          <dt className='text-muted-foreground'>{t('You receive')}</dt>
          <dd className='font-medium'>{formatQuota(summary.inviter_reward)}</dd>
        </div>
        <div className='flex gap-2'>
          <dt className='text-muted-foreground'>
            {t('Your invitee receives')}
          </dt>
          <dd className='font-medium'>{formatQuota(summary.invitee_reward)}</dd>
        </div>
        {summary.inviter_username && (
          <div className='flex min-w-0 gap-2'>
            <dt className='text-muted-foreground shrink-0'>
              {t('Invited by')}
            </dt>
            <dd className='break-all'>{summary.inviter_username}</dd>
          </div>
        )}
      </dl>
      {summary.invitees_preview.length > 0 ? (
        <div className='min-w-0'>
          <p
            ref={previewRef}
            aria-label={t('Invited users')}
            className='line-clamp-2 break-words'
          >
            {summary.invitees_preview.join(', ')}
            {truncated ? ', …' : ''}
          </p>
          {(overflows || truncated) && (
            <ReferralInviteesDialog
              userID={props.userID}
              total={summary.invitees_total}
            />
          )}
        </div>
      ) : (
        <p className='text-muted-foreground'>{t('No invited users yet.')}</p>
      )}
    </div>
  )
}
