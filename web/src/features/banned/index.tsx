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
import { Link, useNavigate } from '@tanstack/react-router'
import { Ban, Clock, Headphones, LogOut, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { getTicketConfig } from '@/features/tickets/api'
import { USER_STATUS } from '@/features/users/constants'
import { useStatus } from '@/hooks/use-status'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

function formatCountdown(
  secondsLeft: number,
  t: (key: string, opts?: Record<string, unknown>) => string
): string {
  if (secondsLeft <= 0) return t('Expired (refreshing...)')
  const days = Math.floor(secondsLeft / 86400)
  const hours = Math.floor((secondsLeft % 86400) / 3600)
  const mins = Math.floor((secondsLeft % 3600) / 60)
  const secs = secondsLeft % 60
  if (days > 0) return `${days}d ${hours}h ${mins}m`
  if (hours > 0) return `${hours}h ${mins}m ${secs}s`
  return `${mins}m ${secs}s`
}

function formatDurationLabel(
  issuedAt: number,
  untilTs: number,
  t: (key: string, opts?: Record<string, unknown>) => string
): string | null {
  if (!untilTs || untilTs <= 0) return null
  const base = issuedAt > 0 && untilTs > issuedAt ? issuedAt : Math.floor(Date.now() / 1000)
  const diffSec = Math.max(0, untilTs - base)
  const days = Math.max(1, Math.round(diffSec / 86400))
  if (diffSec >= 86400) {
    return t('{{count}} Day(s)', { count: days })
  }
  const hours = Math.max(1, Math.round(diffSec / 3600))
  return t('{{count}} Hour(s)', { count: hours })
}

export function BannedAccountPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((s) => s.auth.user)
  const resetAuth = useAuthStore((s) => s.auth.reset)
  const systemName = useSystemConfigStore((s) => s.config.systemName) || 'Platform'
  const { status } = useStatus()
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))

  const { data: ticketConfig } = useQuery({
    queryKey: ['ticket-config'],
    queryFn: getTicketConfig,
    staleTime: 60_000,
  })
  const ticketsEnabled = Boolean(ticketConfig?.data?.enabled)
  const hasTerms = Boolean(status?.user_agreement_enabled)

  const isBanned = user?.status === USER_STATUS.BANNED
  const isSuspended = user?.status === USER_STATUS.SUSPENDED
  const untilTs = isBanned ? (user?.ban_until ?? 0) : (user?.suspended_until ?? 0)
  const issuedAt = isBanned ? (user?.banned_at ?? 0) : (user?.suspended_at ?? 0)
  const reason = isBanned ? (user?.ban_reason ?? '') : (user?.suspend_reason ?? '')
  const durationLabel = formatDurationLabel(issuedAt, untilTs, t)

  useEffect(() => {
    if (!isBanned && !isSuspended) {
      void navigate({ to: '/dashboard', replace: true })
    }
  }, [isBanned, isSuspended, navigate])

  useEffect(() => {
    if (!untilTs || untilTs <= 0) return
    const timer = window.setInterval(() => {
      setNowSec(Math.floor(Date.now() / 1000))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [untilTs])

  const handleSignOut = async () => {
    try {
      await api.post('/api/user/auth/logout')
    } catch {
      // ignore logout error
    } finally {
      resetAuth('complete')
      void navigate({ to: '/sign-in', replace: true })
    }
  }

  const heading = isBanned
    ? durationLabel
      ? t('Banned for {{duration}}', { duration: durationLabel })
      : t('Account Ban Notice')
    : durationLabel
      ? t('Suspended for {{duration}}', { duration: durationLabel })
      : t('Account Suspended')

  return (
    <div className='bg-muted/35 dark:bg-background flex h-full min-h-0 w-full flex-col overflow-y-auto px-4 py-12 sm:px-6'>
      <div className='mx-auto my-auto w-full max-w-[496px]'>
        <div className='relative pt-9'>
          {/* Floating circular emblem peeking above the card */}
          <div className='bg-card ring-border/70 absolute top-0 left-1/2 z-10 flex h-[72px] w-[72px] -translate-x-1/2 items-center justify-center rounded-full shadow-md ring-1'>
            <div
              className={
                isBanned
                  ? 'flex h-12 w-12 items-center justify-center rounded-full bg-red-600 text-white shadow-inner'
                  : 'flex h-12 w-12 items-center justify-center rounded-full bg-amber-500 text-white shadow-inner'
              }
            >
              {isBanned ? (
                <Ban className='h-6 w-6 stroke-[2.25]' />
              ) : (
                <ShieldAlert className='h-6 w-6 stroke-[2.25]' />
              )}
            </div>
          </div>

          <div className='bg-card text-card-foreground border-border/80 rounded-2xl border px-7 pt-14 pb-7 shadow-[0_12px_40px_-16px_rgba(0,0,0,0.16)] sm:px-9 sm:pb-8'>
            <div className='text-center'>
              <h1 className='text-foreground text-2xl font-bold tracking-tight'>
                {heading}
              </h1>
              <p className='text-muted-foreground mt-3 text-sm leading-relaxed'>
                {isBanned ? (
                  <>
                    {t(
                      'Your account on {{site}} has been restricted because our moderation team found activity that breaks the platform rules.',
                      { site: systemName }
                    )}
                    {hasTerms && (
                      <>
                        {' '}
                        {t('Please read the')}{' '}
                        <Link
                          to='/user-agreement'
                          className='text-foreground hover:text-primary font-medium underline underline-offset-4 transition-colors'
                        >
                          {t('Terms of Use')}
                        </Link>
                        .
                      </>
                    )}
                  </>
                ) : (
                  <>
                    {t(
                      'Your account on {{site}} is temporarily on hold. API keys and most dashboard features stay paused until the review period ends.',
                      { site: systemName }
                    )}
                    {hasTerms && (
                      <>
                        {' '}
                        {t('Please read the')}{' '}
                        <Link
                          to='/user-agreement'
                          className='text-foreground hover:text-primary font-medium underline underline-offset-4 transition-colors'
                        >
                          {t('Terms of Use')}
                        </Link>
                        .
                      </>
                    )}
                  </>
                )}
              </p>
            </div>

            <div className='border-border/70 mt-6 space-y-4 border-t pt-5 text-sm'>
              <div className='grid grid-cols-1 gap-2 text-[13px] sm:grid-cols-2'>
                <div className='flex items-baseline gap-1.5'>
                  <span className='text-muted-foreground'>{t('Account')}:</span>
                  <span className='text-foreground font-mono font-medium'>
                    @{user?.username}
                  </span>
                </div>
                <div className='flex items-baseline gap-1.5 sm:justify-end'>
                  <span className='text-muted-foreground'>{t('Reviewed')}:</span>
                  <span className='text-foreground font-medium'>
                    {issuedAt > 0 ? formatTimestamp(issuedAt) : '-'}
                  </span>
                </div>
              </div>

              {reason && (
                <div className='flex items-baseline gap-1.5 text-[13px]'>
                  <span className='text-muted-foreground'>{t('Reason')}:</span>
                  <span className='text-foreground font-medium break-words whitespace-pre-wrap'>
                    {reason}
                  </span>
                </div>
              )}

              <div className='bg-muted/50 border-border/60 rounded-xl border px-4 py-3.5'>
                <div className='text-muted-foreground text-[11px] font-semibold uppercase tracking-wider'>
                  {t('Moderator Note')}
                </div>
                <p className='text-foreground mt-1.5 text-sm font-medium leading-relaxed whitespace-pre-wrap'>
                  {t(
                    'This decision was made after reviewing your account activity. If something does not look right, send us an appeal and we will take another look.'
                  )}
                </p>
              </div>

              <div className='flex flex-wrap items-center justify-between gap-2 text-[13px]'>
                <span className='text-muted-foreground'>
                  {isBanned ? t('Restriction Ends') : t('Suspension Ends')}
                </span>
                <span className='text-foreground font-semibold'>
                  {untilTs > 0
                    ? formatTimestamp(untilTs)
                    : isBanned
                      ? t('Permanent')
                      : t('Until lifted by admin')}
                </span>
              </div>

              {untilTs > 0 && (
                <div className='bg-muted/40 text-muted-foreground flex items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 text-xs'>
                  <span className='flex items-center gap-1.5'>
                    <Clock className='h-3.5 w-3.5 shrink-0' />
                    {t('Time remaining')}
                  </span>
                  <strong className='text-foreground font-mono text-xs'>
                    {formatCountdown(untilTs - nowSec, t)}
                  </strong>
                </div>
              )}

              {(user?.warning_count ?? 0) > 0 && (
                <p className='text-muted-foreground text-center text-xs'>
                  {t('Recorded warnings on this account: {{count}}', {
                    count: user?.warning_count ?? 0,
                  })}
                </p>
              )}
            </div>

            <div className='mt-7 flex flex-col gap-2.5'>
              {ticketsEnabled && (
                <Button
                  className='h-10 w-full rounded-xl font-medium'
                  onClick={() => void navigate({ to: '/tickets' })}
                >
                  <Headphones className='mr-2 h-4 w-4' />
                  {t('Appeal via Support Tickets')}
                </Button>
              )}
              <Button
                variant='outline'
                className='h-10 w-full rounded-xl font-medium'
                onClick={() => void handleSignOut()}
              >
                <LogOut className='mr-2 h-4 w-4' />
                {t('Sign Out')}
              </Button>
            </div>
          </div>
        </div>

        <p className='text-muted-foreground mt-5 px-4 text-center text-xs leading-relaxed'>
          {t(
            'Think this was a mistake? Contact support or submit an appeal and our team will take another look.'
          )}
        </p>
      </div>
    </div>
  )
}
