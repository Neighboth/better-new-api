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
import { CheckCircle2, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { fetchSelfWarnings } from '@/features/warnings/components/global-warning-dialog'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

export function ProfileWarningsCard() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)

  const { data, isLoading } = useQuery({
    queryKey: ['self-warnings', user?.id ?? 0],
    queryFn: fetchSelfWarnings,
    enabled: Boolean(user?.id),
    staleTime: 30_000,
  })

  const ackMutation = useMutation({
    mutationFn: async (warningId: number) => {
      await api.post(`/api/user/self/warnings/${warningId}/acknowledge`)
    },
    onSuccess: () => {
      toast.success(t('Warning acknowledged'))
      void queryClient.invalidateQueries({ queryKey: ['self-warnings'] })
    },
    onError: () => {
      toast.error(t('Failed to acknowledge warning. Please try again.'))
    },
  })

  const warnings = data?.items ?? []

  return (
    <Card>
      <CardHeader className='pb-3'>
        <div className='flex items-center justify-between gap-2'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <ShieldAlert className='h-4 w-4 text-amber-500' />
            {t('Account Warnings')}
          </CardTitle>
          <Badge
            variant={warnings.length > 0 ? 'destructive' : 'secondary'}
            className='text-xs'
          >
            {warnings.length}
          </Badge>
        </div>
        <CardDescription>
          {t(
            'Official moderation warnings issued to your account. Repeated violations may lead to suspension or ban.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <p className='text-muted-foreground text-xs'>{t('Loading...')}</p>
        ) : warnings.length === 0 ? (
          <div className='bg-muted/35 flex items-center gap-2.5 rounded-xl border px-3.5 py-3 text-xs'>
            <CheckCircle2 className='h-4 w-4 shrink-0 text-emerald-500' />
            <span className='text-muted-foreground'>
              {t('You have no warnings on your account. Keep up the great standing!')}
            </span>
          </div>
        ) : (
          <div className='space-y-2.5'>
            {warnings.map((w) => {
              const acknowledged = Boolean(w.acknowledged_at && w.acknowledged_at > 0)
              return (
                <div
                  key={w.id}
                  className='bg-muted/35 border-border/70 space-y-2 rounded-xl border p-3.5'
                >
                  <div className='flex flex-wrap items-center justify-between gap-2'>
                    <div className='flex items-center gap-2'>
                      <Badge
                        variant='outline'
                        className={
                          acknowledged
                            ? 'border-emerald-500/30 text-emerald-600 dark:text-emerald-400'
                            : 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300'
                        }
                      >
                        {acknowledged ? t('Acknowledged') : t('Requires Acknowledgement')}
                      </Badge>
                    </div>
                    <span className='text-muted-foreground text-[11px]'>
                      {w.created_at > 0 ? formatTimestamp(w.created_at) : '-'}
                    </span>
                  </div>
                  <p className='text-foreground text-sm leading-relaxed whitespace-pre-wrap'>
                    {w.reason}
                  </p>
                  {!acknowledged && (
                    <div className='pt-1'>
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={ackMutation.isPending}
                        onClick={() => ackMutation.mutate(w.id)}
                      >
                        {t('Acknowledge')}
                      </Button>
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
