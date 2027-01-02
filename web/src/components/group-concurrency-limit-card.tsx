import { useQuery } from '@tanstack/react-query'
import { Layers } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { IconBadge } from '@/components/ui/icon-badge'
import { Progress } from '@/components/ui/progress'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { api } from '@/lib/api'

type ConcurrencyStatus = {
  group: string
  limit: number
  used: number
  remaining: number
}

export function GroupConcurrencyLimitCard() {
  const { t } = useTranslation()
  const [group, setGroup] = useState('')
  const groups = useQuery({
    queryKey: ['user-concurrency-groups'],
    queryFn: async () =>
      (await api.get('/api/user/self/groups', { skipErrorHandler: true })).data
        .data as Record<string, unknown>,
    staleTime: 60000,
  })
  const query = useQuery({
    queryKey: ['user-concurrency-limit', group],
    queryFn: async () =>
      (
        await api.get<{ data: ConcurrencyStatus }>('/api/user/rate_limit', {
          params: { kind: 'concurrency', ...(group ? { group } : {}) },
          skipErrorHandler: true,
        })
      ).data.data,
    refetchInterval: 3000,
  })
  const data = query.data
  if (!data) return null
  return (
    <section className='bg-card overflow-hidden rounded-2xl border shadow-xs'>
      <div className='flex items-center gap-2 border-b px-4 py-3 sm:px-5'>
        <IconBadge tone='success' size='sm'>
          <Layers />
        </IconBadge>
        <h3 className='text-sm font-semibold'>
          {t('Group Concurrent Request Limit')}
        </h3>
        {Object.keys(groups.data ?? {}).length > 1 ? (
          <Select
            value={group || data.group}
            onValueChange={(value) => setGroup(value ?? '')}
          >
            <SelectTrigger
              aria-label={t('Group')}
              className='ml-auto h-7 max-w-36 text-xs'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Object.keys(groups.data ?? {}).map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <Badge variant='secondary' className='ml-auto text-xs font-medium'>
            {data.group || 'default'}
          </Badge>
        )}
      </div>
      <div className='space-y-3 p-4 sm:p-5'>
        <div className='text-sm font-semibold tabular-nums'>
          {data.limit > 0
            ? t('{{remaining}} / {{limit}} remaining', {
                remaining: data.remaining.toLocaleString(),
                limit: data.limit.toLocaleString(),
              })
            : t('Unlimited')}
        </div>
        <Progress
          value={
            data.limit > 0 ? Math.min(100, (data.used / data.limit) * 100) : 0
          }
          className='h-2 [&_[data-slot=progress-indicator]]:bg-emerald-500'
        />
        <p className='text-muted-foreground text-xs'>
          {t('{{used}} active requests in this group, including streams.', {
            used: data.used.toLocaleString(),
          })}
        </p>
      </div>
    </section>
  )
}
