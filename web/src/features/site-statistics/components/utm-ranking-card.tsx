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
import { ChevronLeft, ChevronRight, Search, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/lib/api'
import { formatNumber, formatTimestamp } from '@/lib/format'

interface UTMCampaignRow {
  id: number
  utm_source: string
  utm_medium: string
  utm_campaign: string
  utm_term: string
  utm_content: string
  clicks: number
  first_click_at?: number
  last_click_at?: number
  first_seen_at?: number
  last_seen_at?: number
  created_at?: number
}

interface UTMListResponse {
  items: UTMCampaignRow[]
  total: number
  total_clicks: number
  page: number
  page_size: number
}

const PAGE_SIZE = 10

export function UtmRankingCard() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false)

  const listQuery = useQuery({
    queryKey: ['admin-utm-campaigns', page, search],
    queryFn: async () => {
      const res = await api.get<{ success: boolean; data?: UTMListResponse }>(
        '/api/admin/utm/campaigns',
        {
          params: { p: page, page_size: PAGE_SIZE, search: search.trim() },
        }
      )
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          total_clicks: 0,
          page: 1,
          page_size: PAGE_SIZE,
        }
      )
    },
    staleTime: 30_000,
  })

  const deleteMutation = useMutation({
    mutationFn: async (id: number) => {
      await api.delete(`/api/admin/utm/campaigns/${id}`)
    },
    onSuccess: () => {
      toast.success(t('Campaign entry deleted'))
      void queryClient.invalidateQueries({ queryKey: ['admin-utm-campaigns'] })
    },
    onError: () => {
      toast.error(t('Failed to delete campaign entry'))
    },
  })

  const clearMutation = useMutation({
    mutationFn: async () => {
      await api.delete('/api/admin/utm/campaigns')
    },
    onSuccess: () => {
      toast.success(t('All UTM records cleared'))
      setClearConfirmOpen(false)
      setPage(1)
      void queryClient.invalidateQueries({ queryKey: ['admin-utm-campaigns'] })
    },
    onError: () => {
      toast.error(t('Failed to clear UTM records'))
    },
  })

  const items = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const totalClicks = listQuery.data?.total_clicks ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const maxClicks = Math.max(1, ...items.map((r) => r.clicks || 0))

  return (
    <>
      <Card>
        <CardHeader>
          <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
            <div>
              <CardTitle className='text-base'>
                {t('Tracked UTM Campaigns')}
              </CardTitle>
              <CardDescription>
                {t('{{campaigns}} campaigns recorded with {{clicks}} total visits.', {
                  campaigns: total,
                  clicks: totalClicks,
                })}
              </CardDescription>
            </div>
            <div className='flex items-center gap-2'>
              <div className='relative w-48'>
                <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2' />
                <Input
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value)
                    setPage(1)
                  }}
                  placeholder={t('Search...')}
                  className='h-8 pl-8 text-xs'
                />
              </div>
              <Button
                type='button'
                variant='outline'
                size='sm'
                className='text-destructive hover:text-destructive h-8 px-2.5 text-xs'
                disabled={total === 0 || clearMutation.isPending}
                onClick={() => setClearConfirmOpen(true)}
              >
                <Trash2 className='mr-1 size-3.5' />
                {t('Clear all')}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className='space-y-3 overflow-x-auto'>
          {listQuery.isLoading ? (
            <div className='text-muted-foreground py-8 text-center text-sm'>
              {t('Loading...')}
            </div>
          ) : items.length === 0 ? (
            <div className='text-muted-foreground py-8 text-center text-sm'>
              {t('No Data')}
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className='w-12'>#</TableHead>
                  <TableHead>{t('Campaign')}</TableHead>
                  <TableHead className='w-44'>{t('Clicks')}</TableHead>
                  <TableHead className='w-36 text-right'>
                    {t('Last seen')}
                  </TableHead>
                  <TableHead className='w-10' />
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((row, index) => {
                  const primaryParts = [
                    row.utm_source,
                    row.utm_medium,
                    row.utm_campaign,
                  ].filter(Boolean)
                  const detailParts = [
                    row.utm_term ? `term: ${row.utm_term}` : '',
                    row.utm_content ? `content: ${row.utm_content}` : '',
                  ].filter(Boolean)
                  const ts =
                    row.last_click_at ||
                    row.last_seen_at ||
                    row.first_click_at ||
                    row.first_seen_at ||
                    row.created_at ||
                    0
                  return (
                    <TableRow key={row.id}>
                      <TableCell className='text-muted-foreground tabular-nums'>
                        {(page - 1) * PAGE_SIZE + index + 1}
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-col'>
                          <span className='max-w-56 truncate font-medium'>
                            {primaryParts.join(' / ') || '-'}
                          </span>
                          {detailParts.length > 0 && (
                            <span className='text-muted-foreground max-w-56 truncate text-xs'>
                              {detailParts.join(' · ')}
                            </span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className='flex items-center gap-2'>
                          <div className='bg-muted h-1.5 w-20 shrink-0 overflow-hidden rounded-full'>
                            <div
                              className='h-full rounded-full bg-blue-500'
                              style={{
                                width: `${((row.clicks || 0) / maxClicks) * 100}%`,
                              }}
                            />
                          </div>
                          <span className='tabular-nums'>
                            {formatNumber(row.clicks || 0)}
                          </span>
                        </div>
                      </TableCell>
                      <TableCell className='text-muted-foreground text-right text-xs whitespace-nowrap'>
                        {ts > 0 ? formatTimestamp(ts) : '-'}
                      </TableCell>
                      <TableCell className='p-1'>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          className='text-destructive hover:text-destructive size-7'
                          onClick={() => deleteMutation.mutate(row.id)}
                          aria-label={t('Delete')}
                        >
                          <Trash2 className='size-3.5' />
                        </Button>
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          )}

          {total > PAGE_SIZE && (
            <div className='flex items-center justify-between border-t pt-3'>
              <span className='text-muted-foreground text-xs'>
                {t('Page {{page}} of {{total}}', {
                  page,
                  total: totalPages,
                })}
              </span>
              <div className='flex items-center gap-1.5'>
                <Button
                  type='button'
                  variant='outline'
                  size='icon'
                  className='h-8 w-8'
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='size-4' />
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='icon'
                  className='h-8 w-8'
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <ConfirmDialog
        open={clearConfirmOpen}
        onOpenChange={setClearConfirmOpen}
        title={t('Clear all UTM campaigns?')}
        desc={t(
          'This permanently deletes all tracked UTM campaign rows and click counts.'
        )}
        confirmText={t('Clear all')}
        destructive
        isLoading={clearMutation.isPending}
        handleConfirm={() => clearMutation.mutate()}
      />
    </>
  )
}
