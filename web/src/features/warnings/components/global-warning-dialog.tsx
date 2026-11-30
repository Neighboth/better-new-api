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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { useStatus } from '@/hooks/use-status'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

export interface SelfWarningItem {
  id: number
  user_id: number
  admin_id: number
  admin_name?: string
  reason: string
  acknowledged_at?: number
  created_at: number
}

export interface SelfWarningsResponse {
  items: SelfWarningItem[]
  total: number
  unacknowledged_count: number
  pending_warnings: SelfWarningItem[]
}

export async function fetchSelfWarnings(): Promise<SelfWarningsResponse> {
  const res = await api.get<{ success: boolean; data?: SelfWarningsResponse }>(
    '/api/user/self/warnings',
    { params: { p: 1, page_size: 50 }, skipErrorHandler: true }
  )
  return (
    res.data?.data ?? {
      items: [],
      total: 0,
      unacknowledged_count: 0,
      pending_warnings: [],
    }
  )
}

export function GlobalWarningDialog() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)
  const accessToken = useAuthStore((s) => s.auth.accessToken)
  const systemName = useSystemConfigStore((s) => s.config.systemName) || 'Platform'
  const { status } = useStatus()

  const [understood, setUnderstood] = useState(false)

  const enabled = Boolean(user && accessToken && user.status === 1)

  const { data } = useQuery({
    queryKey: ['self-warnings', user?.id ?? 0],
    queryFn: fetchSelfWarnings,
    enabled,
    staleTime: 30_000,
    refetchOnWindowFocus: true,
    retry: false,
  })

  const pending = data?.pending_warnings ?? []
  const currentWarning = pending[0] ?? null

  useEffect(() => {
    setUnderstood(false)
  }, [currentWarning?.id])

  const acknowledgeMutation = useMutation({
    mutationFn: async (warningId: number) => {
      const res = await api.post(`/api/user/self/warnings/${warningId}/acknowledge`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to acknowledge warning')
      }
      return res.data.data
    },
    onSuccess: () => {
      setUnderstood(false)
      void queryClient.invalidateQueries({ queryKey: ['self-warnings'] })
    },
    onError: () => {
      toast.error(t('Failed to acknowledge warning. Please try again.'))
    },
  })

  if (!enabled || !currentWarning) {
    return null
  }

  const hasTerms = Boolean(status?.user_agreement_enabled)

  return (
    <div
      role='alertdialog'
      aria-modal='true'
      aria-labelledby='global-warning-title'
      aria-describedby='global-warning-desc'
      className='fixed inset-0 z-[120] flex items-center justify-center bg-black/55 p-4 backdrop-blur-[3px]'
    >
      <div className='relative w-full max-w-[392px] pt-10'>
        {/* Floating shield emblem peeking from the top edge */}
        <div className='bg-card absolute top-0 left-1/2 z-10 flex h-[78px] w-[78px] -translate-x-1/2 items-center justify-center rounded-full shadow-[0_6px_22px_rgba(0,0,0,0.14)]'>
          <svg
            viewBox='0 0 64 64'
            className='h-12 w-12 drop-shadow-xs'
            aria-hidden='true'
          >
            <path
              d='M32 6C24.5 9.8 16.5 11.5 10 12.2v17.6c0 14.2 9.4 24.4 22 28.2 12.6-3.8 22-14 22-28.2V12.2C47.5 11.5 39.5 9.8 32 6z'
              fill='#F26444'
            />
            <rect x='29.3' y='19' width='5.4' height='17.5' rx='2.7' fill='#FFFFFF' />
            <circle cx='32' cy='43.5' r='3.1' fill='#FFFFFF' />
          </svg>
        </div>

        <div className='bg-card text-card-foreground border-border/60 rounded-[26px] border px-7 pt-14 pb-7 shadow-[0_24px_60px_-12px_rgba(0,0,0,0.38)]'>
          <div className='text-center'>
            <h2
              id='global-warning-title'
              className='text-foreground text-[24px] font-bold tracking-tight'
            >
              {t('Warning')}
            </h2>
            {pending.length > 1 && (
              <p className='text-muted-foreground mt-1 text-xs font-medium'>
                {t('Notice 1 of {{count}}', { count: pending.length })}
              </p>
            )}

            <p
              id='global-warning-desc'
              className='text-muted-foreground mt-3 text-[14px] leading-[1.6]'
            >
              {t(
                'We have detected activity on your account that violates our platform rules and could lead to your account being banned.'
              )}
              {hasTerms && (
                <>
                  {' '}
                  {t('Please visit our')}{' '}
                  <a
                    href='/user-agreement'
                    target='_blank'
                    rel='noopener noreferrer'
                    className='text-foreground/85 hover:text-foreground font-semibold underline decoration-2 underline-offset-3 transition-colors'
                  >
                    {t('Terms of Use')}
                  </a>{' '}
                  {t('to learn about what is not permitted on {{site}}.', {
                    site: systemName,
                  })}
                </>
              )}
            </p>
          </div>

          <div className='bg-muted/55 border-border/70 mt-4 rounded-2xl border px-4 py-3 text-left'>
            <div className='flex items-center justify-between gap-2'>
              <span className='text-muted-foreground text-[11px] font-semibold uppercase tracking-wider'>
                {t('Reason')}
              </span>
              {currentWarning.created_at > 0 && (
                <span className='text-muted-foreground text-[11px]'>
                  {formatTimestamp(currentWarning.created_at)}
                </span>
              )}
            </div>
            <p className='text-foreground mt-1 text-[13px] font-medium leading-relaxed whitespace-pre-wrap'>
              {currentWarning.reason}
            </p>
          </div>

          <label className='mt-5 flex cursor-pointer items-start gap-3 select-none'>
            <button
              type='button'
              role='checkbox'
              aria-checked={understood}
              onClick={() => setUnderstood((prev) => !prev)}
              className={cn(
                'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-[5px] border-2 transition-colors',
                understood
                  ? 'border-[#E65A65] bg-[#E65A65] text-white'
                  : 'border-[#D98286] bg-transparent text-transparent hover:border-[#E65A65]'
              )}
            >
              <Check className='h-3.5 w-3.5 stroke-[3]' />
            </button>
            <span className='text-[14px] font-medium leading-snug text-[#C95C63] dark:text-[#F08A90]'>
              {t("I understand. It won't happen again.")}
            </span>
          </label>

          <button
            type='button'
            disabled={!understood || acknowledgeMutation.isPending}
            onClick={() => acknowledgeMutation.mutate(currentWarning.id)}
            className={cn(
              'mt-5 flex h-12 w-full items-center justify-center gap-2 rounded-xl text-[15px] font-semibold text-white transition-all',
              understood && !acknowledgeMutation.isPending
                ? 'cursor-pointer bg-gradient-to-r from-[#F26444] to-[#E64C6E] shadow-md shadow-[#F26444]/25 hover:brightness-105 active:scale-[0.99]'
                : 'cursor-not-allowed bg-[#F6C8CF] text-white/95 dark:bg-[#E64C6E]/30 dark:text-white/50'
            )}
          >
            {acknowledgeMutation.isPending && (
              <Loader2 className='h-4 w-4 animate-spin' />
            )}
            {t('I Promise.')}
          </button>
        </div>
      </div>
    </div>
  )
}
