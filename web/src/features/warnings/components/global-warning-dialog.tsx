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
import { Loader2, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { useStatus } from '@/hooks/use-status'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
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

  const enabled = Boolean(user && accessToken)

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
      className='fixed inset-0 z-[120] flex items-center justify-center bg-black/50 p-4 backdrop-blur-xs'
    >
      <div className='bg-card text-card-foreground border-border w-full max-w-md rounded-2xl border p-6 shadow-xl'>
        <div className='flex flex-col items-center text-center'>
          <div className='bg-destructive/10 text-destructive ring-destructive/20 flex size-12 items-center justify-center rounded-xl ring-1'>
            <ShieldAlert className='size-6' strokeWidth={1.75} />
          </div>

          <h2
            id='global-warning-title'
            className='text-foreground mt-4 text-xl font-semibold tracking-tight'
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
            className='text-muted-foreground mt-2.5 text-sm leading-relaxed'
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
                  className='text-foreground hover:text-primary font-medium underline underline-offset-4 transition-colors'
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

        <div className='bg-muted/50 border-border/70 mt-4 rounded-xl border px-4 py-3 text-left'>
          <div className='flex items-center justify-between gap-2'>
            <span className='text-muted-foreground text-[11px] font-semibold uppercase tracking-wider'>
              {t('Reason')}
            </span>
            {currentWarning.created_at > 0 && (
              <span className='text-muted-foreground text-[11px] tabular-nums'>
                {formatTimestamp(currentWarning.created_at)}
              </span>
            )}
          </div>
          <p className='text-foreground mt-1 text-sm leading-relaxed whitespace-pre-wrap'>
            {currentWarning.reason}
          </p>
        </div>

        <label
          htmlFor='global-warning-pledge'
          className='hover:bg-muted/40 border-border/70 mt-4 flex cursor-pointer items-start gap-3 rounded-xl border px-3.5 py-3 transition-colors select-none'
        >
          <Checkbox
            id='global-warning-pledge'
            checked={understood}
            onCheckedChange={(checked) => setUnderstood(checked === true)}
            className='mt-0.5'
          />
          <span className='text-foreground text-sm leading-snug font-medium'>
            {t("I understand. It won't happen again.")}
          </span>
        </label>

        <Button
          type='button'
          variant='destructive'
          disabled={!understood || acknowledgeMutation.isPending}
          onClick={() => acknowledgeMutation.mutate(currentWarning.id)}
          className='mt-4 h-10 w-full font-semibold'
        >
          {acknowledgeMutation.isPending && (
            <Loader2 className='mr-2 size-4 animate-spin' />
          )}
          {t('I Promise.')}
        </Button>
      </div>
    </div>
  )
}
