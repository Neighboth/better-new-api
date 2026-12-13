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
import {
  AlertTriangle,
  ChevronLeft,
  ChevronRight,
  Loader2,
  Play,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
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
import { Textarea } from '@/components/ui/textarea'
import { VideoJsPlayer } from '@/features/studio/components/video-js-player'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'

import { SettingsSection } from '../components/settings-section'

interface AdminVideoRow {
  key: string
  asset_id?: number
  task_id?: string
  studio_item_id?: string
  user_id: number
  username: string
  prompt: string
  model: string
  video_url: string
  size: number
  created_at: number
  source: string
}

interface AdminVideosResponse {
  items: AdminVideoRow[]
  total: number
  page: number
  page_size: number
}

const PAGE_SIZE_OPTIONS = [10, 20, 50, 100]

export function AdminVideosTable() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [search, setSearch] = useState('')
  const [previewVideo, setPreviewVideo] = useState<AdminVideoRow | null>(null)
  const [deleteTargets, setDeleteTargets] = useState<AdminVideoRow[]>([])
  const [warnTargets, setWarnTargets] = useState<AdminVideoRow[]>([])
  const [warnReason, setWarnReason] = useState('')
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(new Set())

  const listQuery = useQuery({
    queryKey: ['admin-generated-videos', page, pageSize, search],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: AdminVideosResponse
      }>('/api/admin/video/list', {
        params: { p: page, page_size: pageSize, search: search.trim() },
      })
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          page: 1,
          page_size: pageSize,
        }
      )
    },
    staleTime: 15_000,
  })

  const deleteMutation = useMutation({
    mutationFn: async (rows: AdminVideoRow[]) => {
      for (const row of rows) {
        const res = await api.post('/api/admin/video/delete', {
          asset_id: row.asset_id ?? 0,
          task_id: row.task_id ?? '',
          studio_item_id: row.studio_item_id ?? '',
          user_id: row.user_id,
          video_url: row.video_url,
        })
        if (!res.data?.success) {
          throw new Error(res.data?.message || 'Delete failed')
        }
      }
    },
    onSuccess: (_data, rows) => {
      toast.success(t('Video permanently deleted from database and storage'))
      setDeleteTargets([])
      setSelectedKeys((prev) => {
        const next = new Set(prev)
        rows.forEach((row) => next.delete(row.key))
        return next
      })
      void queryClient.invalidateQueries({
        queryKey: ['admin-generated-videos'],
      })
    },
    onError: () => {
      toast.error(t('Failed to delete video'))
    },
  })

  const warnMutation = useMutation({
    mutationFn: async ({
      rows,
      reason,
    }: {
      rows: AdminVideoRow[]
      reason: string
    }) => {
      const userIds = [
        ...new Set(rows.map((row) => row.user_id).filter((id) => id > 0)),
      ]
      for (const userId of userIds) {
        const res = await api.post(`/api/user/${userId}/warn`, { reason })
        if (!res.data?.success) {
          throw new Error(res.data?.message || 'Warning failed')
        }
      }
    },
    onSuccess: (_data, vars) => {
      toast.success(
        t('Warning issued to {{count}} user(s)', {
          count: new Set(vars.rows.map((r) => r.user_id).filter((id) => id > 0))
            .size,
        })
      )
      setWarnTargets([])
      setWarnReason('')
      setSelectedKeys(new Set())
    },
    onError: () => {
      toast.error(t('Failed to issue warning'))
    },
  })

  const items = listQuery.data?.items ?? []
  const total = listQuery.data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const pageKeys = items.map((item) => item.key)
  const allPageSelected =
    pageKeys.length > 0 && pageKeys.every((key) => selectedKeys.has(key))
  const selectedRows = items.filter((item) => selectedKeys.has(item.key))

  const toggleAllPage = (checked: boolean) => {
    setSelectedKeys((prev) => {
      const next = new Set(prev)
      pageKeys.forEach((key) => {
        if (checked) next.add(key)
        else next.delete(key)
      })
      return next
    })
  }

  const toggleRow = (key: string, checked: boolean) => {
    setSelectedKeys((prev) => {
      const next = new Set(prev)
      if (checked) next.add(key)
      else next.delete(key)
      return next
    })
  }

  return (
    <>
      <SettingsSection
        title={t('Generated Videos Moderation')}
        description={t(
          'Inspect all generated videos across users, play them with the Studio player, issue moderation warnings, or permanently delete videos from both database and storage.'
        )}
        actions={
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void listQuery.refetch()}
            disabled={listQuery.isFetching}
          >
            <RefreshCw
              className={
                listQuery.isFetching
                  ? 'mr-1.5 size-3.5 animate-spin'
                  : 'mr-1.5 size-3.5'
              }
            />
            {t('Refresh')}
          </Button>
        }
      >
        <div className='space-y-3'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='relative w-full max-w-sm'>
              <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2' />
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value)
                  setPage(1)
                }}
                placeholder={t('Search username, prompt, model...')}
                className='pl-9'
              />
            </div>
            <span className='text-muted-foreground text-xs'>
              {t('Total: {{count}}', { count: total })}
            </span>
          </div>

          {selectedRows.length > 0 && (
            <div className='bg-muted/40 flex flex-wrap items-center gap-2 rounded-xl border px-3 py-2'>
              <span className='text-muted-foreground text-xs'>
                {t('{{count}} selected', { count: selectedRows.length })}
              </span>
              <div className='ms-auto flex flex-wrap items-center gap-2'>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  className='h-8 gap-1.5 text-xs'
                  disabled={warnMutation.isPending}
                  onClick={() => {
                    setWarnTargets(selectedRows)
                    setWarnReason('')
                  }}
                >
                  <AlertTriangle className='size-3.5' />
                  {t('Warn selected')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant='destructive'
                  className='h-8 gap-1.5 text-xs'
                  disabled={deleteMutation.isPending}
                  onClick={() => setDeleteTargets(selectedRows)}
                >
                  <Trash2 className='size-3.5' />
                  {t('Delete selected')}
                </Button>
                <Button
                  type='button'
                  size='sm'
                  variant='ghost'
                  className='h-8 text-xs'
                  onClick={() => setSelectedKeys(new Set())}
                >
                  {t('Clear')}
                </Button>
              </div>
            </div>
          )}

          <div className='overflow-x-auto rounded-xl border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className='w-10'>
                    <Checkbox
                      checked={allPageSelected}
                      aria-label={t('Select all on this page')}
                      onCheckedChange={(checked) =>
                        toggleAllPage(checked === true)
                      }
                    />
                  </TableHead>
                  <TableHead className='w-36'>{t('User')}</TableHead>
                  <TableHead>{t('Prompt')}</TableHead>
                  <TableHead className='w-40'>{t('Model')}</TableHead>
                  <TableHead className='w-40'>{t('Date')}</TableHead>
                  <TableHead className='w-28'>{t('Video')}</TableHead>
                  <TableHead className='w-28 text-right'>
                    {t('Actions')}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {listQuery.isLoading && (
                  <TableRow>
                    <TableCell
                      colSpan={7}
                      className='text-muted-foreground py-8 text-center text-sm'
                    >
                      <Loader2 className='mx-auto size-5 animate-spin' />
                    </TableCell>
                  </TableRow>
                )}
                {!listQuery.isLoading && items.length === 0 && (
                  <TableRow>
                    <TableCell
                      colSpan={7}
                      className='text-muted-foreground py-8 text-center text-sm'
                    >
                      {t('No generated videos found')}
                    </TableCell>
                  </TableRow>
                )}
                {!listQuery.isLoading &&
                  items.map((row) => (
                    <TableRow key={row.key}>
                      <TableCell>
                        <Checkbox
                          checked={selectedKeys.has(row.key)}
                          aria-label={t('Select video')}
                          onCheckedChange={(checked) =>
                            toggleRow(row.key, checked === true)
                          }
                        />
                      </TableCell>
                      <TableCell className='font-mono text-xs font-medium'>
                        <div className='max-w-32 truncate' title={row.username}>
                          {row.username || `#${row.user_id}`}
                        </div>
                      </TableCell>
                      <TableCell className='max-w-xs'>
                        <p
                          className='line-clamp-2 text-xs leading-relaxed'
                          title={row.prompt}
                        >
                          {row.prompt || '-'}
                        </p>
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant='outline'
                          className='max-w-36 truncate font-mono text-[11px]'
                        >
                          {row.model || '-'}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-muted-foreground text-xs whitespace-nowrap'>
                        {row.created_at > 0
                          ? formatTimestamp(row.created_at)
                          : '-'}
                      </TableCell>
                      <TableCell>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          className='h-8 gap-1.5 text-xs'
                          onClick={() => setPreviewVideo(row)}
                        >
                          <Play className='size-3.5 fill-current' />
                          {t('Watch')}
                        </Button>
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='flex items-center justify-end gap-1'>
                          <Button
                            type='button'
                            size='icon'
                            variant='ghost'
                            className='size-8 text-amber-600 hover:bg-amber-500/10 hover:text-amber-700 dark:text-amber-400'
                            title={t('Warn User')}
                            disabled={row.user_id <= 0}
                            onClick={() => {
                              setWarnTargets([row])
                              setWarnReason('')
                            }}
                          >
                            <AlertTriangle className='size-4' />
                          </Button>
                          <Button
                            type='button'
                            size='icon'
                            variant='ghost'
                            className='text-destructive hover:text-destructive hover:bg-destructive/10 size-8'
                            title={t('Delete Permanently')}
                            onClick={() => setDeleteTargets([row])}
                          >
                            <Trash2 className='size-4' />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
              </TableBody>
            </Table>
          </div>

          {total > 0 && (
            <div className='flex flex-wrap items-center justify-between gap-2 pt-1'>
              <span className='text-muted-foreground text-xs'>
                {t('Page {{page}} of {{total}}', { page, total: totalPages })}
              </span>
              <div className='flex flex-wrap items-center gap-2'>
                <Select
                  value={String(pageSize)}
                  onValueChange={(value) => {
                    setPageSize(Number(value) || 10)
                    setPage(1)
                    setSelectedKeys(new Set())
                  }}
                >
                  <SelectTrigger className='h-8 w-[110px] text-xs'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {PAGE_SIZE_OPTIONS.map((size) => (
                      <SelectItem key={size} value={String(size)}>
                        {t('{{count}} per page', { count: size })}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={page <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  <ChevronLeft className='size-4' />
                  {t('Previous')}
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={page >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  {t('Next')}
                  <ChevronRight className='size-4' />
                </Button>
              </div>
            </div>
          )}
        </div>
      </SettingsSection>

      {/* Studio Video Player Preview Dialog */}
      <Dialog
        open={Boolean(previewVideo)}
        onOpenChange={(open) => {
          if (!open) setPreviewVideo(null)
        }}
      >
        <DialogContent className='flex flex-col overflow-y-auto sm:max-w-3xl'>
          <DialogHeader className='max-h-[min(10rem,30dvh)] min-h-6 overflow-y-auto pr-6'>
            <DialogTitle className='flex shrink-0 flex-wrap items-center gap-2 text-base wrap-anywhere'>
              <span>
                {previewVideo?.username || `#${previewVideo?.user_id}`}
              </span>
              {previewVideo?.model && (
                <Badge
                  variant='secondary'
                  className='h-auto max-w-full rounded-lg font-mono text-xs whitespace-normal'
                >
                  {previewVideo.model}
                </Badge>
              )}
            </DialogTitle>
            {previewVideo?.prompt && (
              <DialogDescription className='shrink-0 text-xs wrap-anywhere whitespace-pre-wrap'>
                {previewVideo.prompt}
              </DialogDescription>
            )}
          </DialogHeader>
          {previewVideo && (
            <VideoJsPlayer
              src={previewVideo.video_url}
              autoPlay
              controls
              className='max-h-[65dvh] min-h-[var(--video-control-height)] rounded-xl bg-black'
            />
          )}
        </DialogContent>
      </Dialog>

      {/* Warn User Dialog */}
      <Dialog
        open={warnTargets.length > 0}
        onOpenChange={(open) => {
          if (!open && !warnMutation.isPending) {
            setWarnTargets([])
            setWarnReason('')
          }
        }}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <AlertTriangle className='size-4 text-amber-500' />
              {t('Issue User Warning')}
            </DialogTitle>
            <DialogDescription>
              {warnTargets.length > 1
                ? t(
                    'Send an official moderation warning to {{count}} users. Each user will receive an email and must acknowledge the warning popup on their next visit.',
                    {
                      count: new Set(
                        warnTargets.map((r) => r.user_id).filter((id) => id > 0)
                      ).size,
                    }
                  )
                : t(
                    'Send an official moderation warning to {{user}}. The user will receive an email and must acknowledge the warning popup on their next visit.',
                    {
                      user:
                        warnTargets[0]?.username ||
                        `#${warnTargets[0]?.user_id}`,
                    }
                  )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3 py-1'>
            <div className='space-y-1.5'>
              <Label>{t('Warning Reason')}</Label>
              <Textarea
                rows={4}
                value={warnReason}
                onChange={(e) => setWarnReason(e.target.value)}
                placeholder={t(
                  'e.g. Generated prohibited or inappropriate video content in violation of our Terms of Use.'
                )}
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              disabled={warnMutation.isPending}
              onClick={() => setWarnTargets([])}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='button'
              disabled={
                !warnReason.trim() ||
                warnMutation.isPending ||
                warnTargets.length === 0
              }
              onClick={() => {
                if (warnTargets.length > 0) {
                  warnMutation.mutate({
                    rows: warnTargets,
                    reason: warnReason.trim(),
                  })
                }
              }}
            >
              {warnMutation.isPending && (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              )}
              {t('Send Warning')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Permanent Delete Confirmation */}
      <ConfirmDialog
        open={deleteTargets.length > 0}
        onOpenChange={(open) => {
          if (!open) setDeleteTargets([])
        }}
        title={t('Permanently delete video?')}
        desc={
          deleteTargets.length > 1
            ? t(
                'This will permanently remove {{count}} videos from disk storage and purge their database records. This action cannot be undone.',
                { count: deleteTargets.length }
              )
            : t(
                'This will permanently remove the video file from disk storage and purge its database records. This action cannot be undone.'
              )
        }
        confirmText={t('Delete Permanently')}
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => {
          if (deleteTargets.length > 0) deleteMutation.mutate(deleteTargets)
        }}
      />
    </>
  )
}
