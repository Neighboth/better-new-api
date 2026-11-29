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
import { useNavigate } from '@tanstack/react-router'
import {
  AlertTriangle,
  Ban,
  Clock,
  Headphones,
  LogOut,
  ShieldAlert,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { getTicketConfig } from '@/features/tickets/api'
import { USER_STATUS } from '@/features/users/constants'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

function formatCountdown(secondsLeft: number, t: (key: string, opts?: any) => string): string {
  if (secondsLeft <= 0) return t('Expired (refreshing...)')
  const days = Math.floor(secondsLeft / 86400)
  const hours = Math.floor((secondsLeft % 86400) / 3600)
  const mins = Math.floor((secondsLeft % 3600) / 60)
  const secs = secondsLeft % 60
  if (days > 0) return `${days}d ${hours}h ${mins}m`
  if (hours > 0) return `${hours}h ${mins}m ${secs}s`
  return `${mins}m ${secs}s`
}

export function BannedAccountPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((s) => s.auth.user)
  const resetAuth = useAuthStore((s) => s.auth.reset)
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))

  const { data: ticketConfig } = useQuery({
    queryKey: ['ticket-config'],
    queryFn: getTicketConfig,
    staleTime: 60_000,
  })
  const ticketsEnabled = Boolean(ticketConfig?.data?.enabled)

  const isBanned = user?.status === USER_STATUS.BANNED
  const isSuspended = user?.status === USER_STATUS.SUSPENDED
  const untilTs = isBanned ? (user?.ban_until ?? 0) : (user?.suspended_until ?? 0)
  const issuedAt = isBanned ? (user?.banned_at ?? 0) : (user?.suspended_at ?? 0)
  const reason = isBanned ? (user?.ban_reason ?? '') : (user?.suspend_reason ?? '')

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

  return (
    <div className='flex h-full min-h-0 w-full flex-col overflow-y-auto bg-gradient-to-b from-red-950/15 via-background to-background p-4 md:p-8'>
      <div className='mx-auto my-auto w-full max-w-2xl space-y-5'>
        <Card className='border-red-600/50 bg-card shadow-lg ring-1 ring-red-600/20'>
          <CardHeader className='border-b border-red-600/25 bg-red-600/10 pb-5'>
            <div className='flex items-start gap-3.5'>
              <div className='flex h-12 w-12 shrink-0 items-center justify-center rounded-xl bg-red-600 text-white shadow-sm'>
                {isBanned ? <Ban className='h-6 w-6' /> : <ShieldAlert className='h-6 w-6' />}
              </div>
              <div className='min-w-0 flex-1 space-y-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <CardTitle className='text-lg text-red-700 dark:text-red-400'>
                    {isBanned
                      ? t('Your Account Has Been Banned')
                      : t('Your Account Is Temporarily Suspended')}
                  </CardTitle>
                  <Badge variant='destructive' className='bg-red-600 text-white'>
                    {isBanned ? t('Banned') : t('Suspended')}
                  </Badge>
                </div>
                <p className='text-muted-foreground text-xs leading-relaxed'>
                  {isBanned
                    ? t(
                        'API keys, model access, and standard dashboard pages are disabled while this ban is active.'
                      )
                    : t(
                        'API access and normal console pages are temporarily paused until your suspension expires or is lifted by an administrator.'
                      )}
                </p>
              </div>
            </div>
          </CardHeader>

          <CardContent className='space-y-4 pt-5'>
            <div className='rounded-lg border border-red-600/30 bg-red-600/5 p-4'>
              <div className='text-xs font-semibold uppercase tracking-wide text-red-700 dark:text-red-400'>
                {isBanned ? t('Ban Reason') : t('Suspension Reason')}
              </div>
              <p className='text-foreground mt-1.5 text-sm leading-relaxed whitespace-pre-wrap'>
                {reason || t('Violation of platform terms of service.')}
              </p>
            </div>

            <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
              <div className='bg-muted/30 rounded-lg border p-3'>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Account')}
                </div>
                <div className='mt-0.5 truncate font-mono text-sm font-medium'>
                  @{user?.username}
                </div>
              </div>
              <div className='bg-muted/30 rounded-lg border p-3'>
                <div className='text-muted-foreground text-[11px]'>
                  {isBanned ? t('Banned At') : t('Suspended At')}
                </div>
                <div className='mt-0.5 text-sm font-medium'>
                  {issuedAt > 0 ? formatTimestamp(issuedAt) : '-'}
                </div>
              </div>
              <div className='bg-muted/30 rounded-lg border p-3'>
                <div className='text-muted-foreground text-[11px]'>
                  {isBanned ? t('Unban Date') : t('Suspension Ends')}
                </div>
                <div className='mt-0.5 text-sm font-semibold text-red-700 dark:text-red-400'>
                  {untilTs > 0
                    ? formatTimestamp(untilTs)
                    : isBanned
                      ? t('Permanent')
                      : t('Until lifted by admin')}
                </div>
              </div>
            </div>

            {untilTs > 0 && (
              <div className='flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-800 dark:text-amber-300'>
                <Clock className='h-4 w-4 shrink-0' />
                <span>
                  {t('Time remaining until automatic restoration')}:{' '}
                  <strong className='font-mono'>
                    {formatCountdown(untilTs - nowSec, t)}
                  </strong>
                </span>
              </div>
            )}

            {(user?.warning_count ?? 0) > 0 && (
              <div className='flex items-center gap-2 rounded-lg border px-3.5 py-2 text-xs text-muted-foreground'>
                <AlertTriangle className='h-3.5 w-3.5 text-amber-500' />
                <span>
                  {t('Recorded warnings on this account: {{count}}', {
                    count: user?.warning_count ?? 0,
                  })}
                </span>
              </div>
            )}

            <div className='flex flex-wrap items-center justify-between gap-2 pt-2'>
              {ticketsEnabled ? (
                <Button
                  className='bg-red-600 text-white hover:bg-red-700'
                  onClick={() => void navigate({ to: '/tickets' })}
                >
                  <Headphones className='mr-1.5 h-4 w-4' />
                  {t('Appeal via Support Tickets')}
                </Button>
              ) : (
                <span className='text-muted-foreground text-xs'>
                  {t('Please contact an administrator if you believe this action was taken in error.')}
                </span>
              )}
              <Button variant='outline' onClick={() => void handleSignOut()}>
                <LogOut className='mr-1.5 h-4 w-4' />
                {t('Sign Out')}
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
