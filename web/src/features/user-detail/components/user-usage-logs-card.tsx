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
import { Eye, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { DetailsDialog } from '@/features/usage-logs/components/dialogs/details-dialog'
import type { UsageLog } from '@/features/usage-logs/data/schema'
import { getLogTypeConfig } from '@/features/usage-logs/lib/utils'
import {
  formatLogQuota,
  formatTimestamp,
  formatTokens,
  formatUseTime,
} from '@/lib/format'

import { getUserDetailLogs } from '../api'

interface RawUserLog {
  id?: number
  user_id?: number
  created_at?: number
  type?: number
  content?: string
  username?: string
  token_name?: string
  model_name?: string
  quota?: number
  prompt_tokens?: number
  completion_tokens?: number
  use_time?: number
  is_stream?: boolean
  channel?: number
  channel_name?: string | null
  token_id?: number
  group?: string
  ip?: string
  other?: string
  request_id?: string
  upstream_request_id?: string
}

function toUsageLog(raw: RawUserLog): UsageLog {
  return {
    id: Number(raw.id ?? 0),
    user_id: Number(raw.user_id ?? 0),
    created_at: Number(raw.created_at ?? 0),
    type: Number(raw.type ?? 0),
    content: raw.content ?? '',
    username: raw.username ?? '',
    token_name: raw.token_name ?? '',
    model_name: raw.model_name ?? '',
    quota: Number(raw.quota ?? 0),
    prompt_tokens: Number(raw.prompt_tokens ?? 0),
    completion_tokens: Number(raw.completion_tokens ?? 0),
    use_time: Number(raw.use_time ?? 0),
    is_stream: Boolean(raw.is_stream),
    channel: Number(raw.channel ?? 0),
    channel_name: raw.channel_name ?? '',
    token_id: Number(raw.token_id ?? 0),
    group: raw.group ?? '',
    ip: raw.ip ?? '',
    other: raw.other ?? '',
    request_id: raw.request_id ?? '',
    upstream_request_id: raw.upstream_request_id ?? '',
  }
}

export function UserUsageLogsCard({
  userId,
  totalHint,
}: {
  userId: number
  totalHint?: number
}) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [detailLog, setDetailLog] = useState<UsageLog | null>(null)

  const logsQuery = useQuery({
    queryKey: ['user-detail-usage-logs', userId, page, pageSize],
    queryFn: async () => {
      const res = await getUserDetailLogs(userId, page, pageSize)
      if (!res.success || !res.data) {
        return { items: [] as RawUserLog[], total: 0, page, page_size: pageSize }
      }
      return res.data as {
        items: RawUserLog[]
        total: number
        page: number
        page_size: number
      }
    },
    enabled: Number.isFinite(userId) && userId > 0,
    staleTime: 10_000,
  })

  const logs = (logsQuery.data?.items ?? []).map(toUsageLog)
  const total = logsQuery.data?.total ?? totalHint ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  return (
    <Card>
      <CardHeader className='flex flex-col gap-2 pb-3 sm:flex-row sm:items-center sm:justify-between'>
        <CardTitle className='text-sm'>{t('Usage Logs')}</CardTitle>
        <div className='flex items-center gap-2'>
          <span className='text-muted-foreground text-xs tabular-nums'>
            {t('Total {{total}} records', { total })}
          </span>
          <Select
            value={String(pageSize)}
            onValueChange={(value) => {
              setPageSize(Number(value) || 20)
              setPage(1)
            }}
          >
            <SelectTrigger className='h-7 w-28 text-xs'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {[10, 20, 50, 100].map((size) => (
                <SelectItem key={size} value={String(size)}>
                  {size} / {t('page')}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </CardHeader>
      <CardContent className='space-y-3 pt-0'>
        {logsQuery.isLoading ? (
          <div className='flex justify-center py-6'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : logs.length === 0 ? (
          <p className='text-muted-foreground text-sm'>{t('No usage logs yet.')}</p>
        ) : (
          <>
            <div className='overflow-x-auto'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('Time')}</TableHead>
                    <TableHead>{t('Type')}</TableHead>
                    <TableHead>{t('Token')}</TableHead>
                    <TableHead>{t('Model')}</TableHead>
                    <TableHead>{t('Channel')}</TableHead>
                    <TableHead className='text-center'>{t('Stream')}</TableHead>
                    <TableHead className='text-right'>{t('Prompt Tokens')}</TableHead>
                    <TableHead className='text-right'>
                      {t('Completion Tokens')}
                    </TableHead>
                    <TableHead className='text-right'>{t('Cost')}</TableHead>
                    <TableHead className='text-right'>{t('Timing')}</TableHead>
                    <TableHead className='text-right'>{t('Details')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {logs.map((log) => {
                    const typeConfig = getLogTypeConfig(log.type)
                    return (
                      <TableRow key={log.id}>
                        <TableCell className='text-xs whitespace-nowrap'>
                          {formatTimestamp(log.created_at)}
                        </TableCell>
                        <TableCell>
                          <Badge variant='outline' className='text-[10px]'>
                            {t(typeConfig.label)}
                          </Badge>
                        </TableCell>
                        <TableCell className='max-w-[140px] truncate font-mono text-xs'>
                          {log.token_name || '-'}
                        </TableCell>
                        <TableCell
                          className='max-w-[180px] truncate font-mono text-xs'
                          title={log.model_name}
                        >
                          {log.model_name || '-'}
                        </TableCell>
                        <TableCell className='max-w-[140px] truncate font-mono text-xs'>
                          {log.channel_name
                            ? `${log.channel_name} #${log.channel}`
                            : `#${log.channel}`}
                        </TableCell>
                        <TableCell className='text-center text-xs'>
                          {log.is_stream ? t('Yes') : t('No')}
                        </TableCell>
                        <TableCell className='text-right font-mono text-xs'>
                          {formatTokens(log.prompt_tokens)}
                        </TableCell>
                        <TableCell className='text-right font-mono text-xs'>
                          {formatTokens(log.completion_tokens)}
                        </TableCell>
                        <TableCell className='text-right font-mono text-xs'>
                          {formatLogQuota(log.quota)}
                        </TableCell>
                        <TableCell className='text-right font-mono text-xs'>
                          {log.use_time > 0 ? formatUseTime(log.use_time) : '-'}
                        </TableCell>
                        <TableCell className='text-right'>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            className='h-7 w-7'
                            title={t('Click to view full details')}
                            onClick={() => setDetailLog(log)}
                          >
                            <Eye className='h-3.5 w-3.5' />
                          </Button>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
            <div className='flex items-center justify-between pt-1 text-xs'>
              <span className='text-muted-foreground'>
                {t('Page {{page}} of {{total}}', { page, total: totalPages })}
              </span>
              <div className='flex items-center gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={page <= 1 || logsQuery.isFetching}
                  onClick={() => setPage((prev) => Math.max(1, prev - 1))}
                >
                  {t('Previous')}
                </Button>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={page >= totalPages || logsQuery.isFetching}
                  onClick={() => setPage((prev) => Math.min(totalPages, prev + 1))}
                >
                  {t('Next')}
                </Button>
              </div>
            </div>
          </>
        )}
      </CardContent>
      {detailLog && (
        <DetailsDialog
          log={detailLog}
          isAdmin
          open={Boolean(detailLog)}
          onOpenChange={(open) => {
            if (!open) setDetailLog(null)
          }}
        />
      )}
    </Card>
  )
}
