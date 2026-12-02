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
import dayjs from 'dayjs'
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  Copy,
  Download,
  Headphones,
  Loader2,
  MessageSquare,
  Search,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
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
import {
  adminBulkDeleteTickets,
  adminBulkUpdateTicketStatus,
  adminDeleteTicket,
  adminGetAllTickets,
  adminPermanentDeleteTicket,
  adminUpdateTicket,
  downloadTicketTranscript,
} from '@/features/tickets/api'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import {
  TicketCategoryBadge,
  TicketPriorityBadge,
} from '@/features/tickets/components/ticket-badges'
import { TicketDetailView } from '@/features/tickets/components/ticket-detail-view'
import type { Ticket } from '@/features/tickets/types'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export function AdminTicketsPage() {
  const { t } = useTranslation()
  const { auth } = useAuthStore()
  const { copyToClipboard } = useCopyToClipboard()
  const [selectedTicketId, setSelectedTicketId] = useState<number | null>(null)
  const [tickets, setTickets] = useState<Ticket[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [statusFilter, setStatusFilter] = useState<string>('all')
  const [categoryFilter, setCategoryFilter] = useState<string>('all')
  const [priorityFilter, setPriorityFilter] = useState<string>('all')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set())
  const [bulkStatusLoading, setBulkStatusLoading] = useState(false)
  const [confirmAction, setConfirmAction] = useState<{
    kind: 'delete' | 'permanent' | 'bulk-delete'
    id?: number
    ids?: number[]
  } | null>(null)
  const [confirmLoading, setConfirmLoading] = useState(false)

  const isLiveActive = (tk: { is_live_support?: boolean; last_reply_at?: number; created_at?: number }) => {
    if (!tk.is_live_support) return false
    const lastTime = tk.last_reply_at || tk.created_at || 0
    const now = Math.floor(Date.now() / 1000)
    return (now - lastTime) <= 600
  }

  const fetchTickets = async (targetPage = page, targetPageSize = pageSize) => {
    try {
      setLoading(true)
      const res = await adminGetAllTickets({
        status: statusFilter === 'all' ? undefined : statusFilter,
        category: categoryFilter === 'all' ? undefined : categoryFilter,
        priority: priorityFilter === 'all' ? undefined : priorityFilter,
        search: search.trim() || undefined,
        page: targetPage,
        pageSize: targetPageSize,
      })
      if (res.success && res.data) {
        const sorted = (res.data.items || []).slice().sort((a, b) => {
          const aLive = isLiveActive(a)
          const bLive = isLiveActive(b)
          if (aLive && !bLive) return -1
          if (!aLive && bLive) return 1
          return (b.last_reply_at || b.created_at || 0) - (a.last_reply_at || a.created_at || 0)
        })
        setTickets(sorted)
        setTotal(res.data.total || 0)
        setSelectedIds(new Set())
      } else {
        toast.error(res.message || t('Failed to load tickets'))
      }
    } catch {
      toast.error(t('Failed to load tickets'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void fetchTickets(page, pageSize)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [statusFilter, categoryFilter, priorityFilter, page, pageSize])

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (page === 1) {
      void fetchTickets(1, pageSize)
    } else {
      setPage(1)
    }
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  const handleStatusChange = async (ticketId: number, newStatus: string) => {
    try {
      const res = await adminUpdateTicket(ticketId, { status: newStatus })
      if (res.success) {
        toast.success(t('Ticket status updated'))
        setTickets((prev) =>
          prev.map((tk) =>
            tk.id === ticketId ? { ...tk, status: newStatus as any } : tk
          )
        )
      } else {
        toast.error(res.message || t('Failed to update ticket status'))
      }
    } catch {
      toast.error(t('Failed to update ticket status'))
    }
  }

  const handleDelete = (ticketId: number) => {
    setConfirmAction({ kind: 'delete', id: ticketId })
  }

  const handlePermanentDelete = (ticketId: number) => {
    setConfirmAction({ kind: 'permanent', id: ticketId })
  }

  const selectedTickets = useMemo(
    () => tickets.filter((tk) => selectedIds.has(tk.id)),
    [tickets, selectedIds]
  )
  const allPageSelected =
    tickets.length > 0 && tickets.every((tk) => selectedIds.has(tk.id))

  const toggleSelectAll = () => {
    if (allPageSelected) {
      setSelectedIds(new Set())
    } else {
      setSelectedIds(new Set(tickets.map((tk) => tk.id)))
    }
  }

  const toggleSelectOne = (id: number) => {
    setSelectedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) {
        next.delete(id)
      } else {
        next.add(id)
      }
      return next
    })
  }

  const handleBulkCopyUniqueIPs = async () => {
    const uniqueIPs = Array.from(
      new Set(
        selectedTickets
          .map((tk) => (tk.client_ip || '').trim())
          .filter((ip) => ip.length > 0)
      )
    )
    if (uniqueIPs.length === 0) {
      toast.info(t('No IP addresses found in selected tickets'))
      return
    }
    const ok = await copyToClipboard(uniqueIPs.join('\n'))
    if (ok) {
      toast.success(
        t('Copied {{count}} unique IP addresses', { count: uniqueIPs.length })
      )
    }
  }

  const handleBulkStatus = async (status: string) => {
    const ids = Array.from(selectedIds)
    if (ids.length === 0) return
    setBulkStatusLoading(true)
    try {
      const res = await adminBulkUpdateTicketStatus(ids, status)
      if (res.success) {
        toast.success(
          t('Updated status for {{count}} tickets', {
            count: res.data?.updated ?? ids.length,
          })
        )
        setSelectedIds(new Set())
        void fetchTickets(page, pageSize)
      } else {
        toast.error(res.message || t('Failed to update ticket status'))
      }
    } catch {
      toast.error(t('Failed to update ticket status'))
    } finally {
      setBulkStatusLoading(false)
    }
  }

  const runConfirmedAction = async () => {
    if (!confirmAction) return
    setConfirmLoading(true)
    try {
      if (confirmAction.kind === 'bulk-delete') {
        const ids = confirmAction.ids ?? []
        const res = await adminBulkDeleteTickets(ids)
        if (res.success) {
          toast.success(
            t('Deleted {{count}} tickets', {
              count: res.data?.deleted ?? ids.length,
            })
          )
          setSelectedIds(new Set())
          setConfirmAction(null)
          void fetchTickets(page, pageSize)
        } else {
          toast.error(res.message || t('Failed to delete ticket'))
        }
        return
      }
      const targetId = confirmAction.id!
      const res =
        confirmAction.kind === 'permanent'
          ? await adminPermanentDeleteTicket(targetId)
          : await adminDeleteTicket(targetId)
      if (res.success) {
        toast.success(
          confirmAction.kind === 'permanent'
            ? t('The ticket was permanently deleted from the database')
            : t('Ticket deleted successfully')
        )
        setTickets((prev) => prev.filter((tk) => tk.id !== targetId))
        setTotal((prev) => Math.max(0, prev - 1))
        setConfirmAction(null)
        if (tickets.length <= 1 && page > 1) {
          setPage((prev) => Math.max(1, prev - 1))
        } else {
          void fetchTickets(page, pageSize)
        }
      } else {
        toast.error(
          res.message ||
            (confirmAction.kind === 'permanent'
              ? t('The delete failed')
              : t('Failed to delete ticket'))
        )
      }
    } catch {
      toast.error(
        confirmAction.kind === 'permanent'
          ? t('The delete failed')
          : t('Failed to delete ticket')
      )
    } finally {
      setConfirmLoading(false)
    }
  }

  if (selectedTicketId !== null) {
    return (
      <div className='h-full flex-1 overflow-y-auto p-4 md:p-6'>
        <TicketDetailView
          ticketId={selectedTicketId}
          isAdminView={true}
          onBack={() => {
            setSelectedTicketId(null)
            void fetchTickets()
          }}
        />
      </div>
    )
  }

  const openCount = tickets.filter((tk) => tk.status === 'open').length
  const answeredCount = tickets.filter((tk) => tk.status === 'answered').length
  const closedCount = tickets.filter((tk) => tk.status === 'closed').length

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <span className='truncate'>{t('Ticket Management')}</span>
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-6'>
          {/* Summary Cards */}
      <div className='grid gap-4 md:grid-cols-4'>
        <Card>
          <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
            <CardTitle className='text-sm font-medium'>{t('Total Tickets')}</CardTitle>
            <MessageSquare className='h-4 w-4 text-muted-foreground' />
          </CardHeader>
          <CardContent>
            <div className='text-2xl font-bold'>{total}</div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
            <CardTitle className='text-sm font-medium'>{t('Open / Unanswered')}</CardTitle>
            <Clock className='h-4 w-4 text-amber-500' />
          </CardHeader>
          <CardContent>
            <div className='text-2xl font-bold text-amber-500'>{openCount}</div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
            <CardTitle className='text-sm font-medium'>{t('Answered')}</CardTitle>
            <Headphones className='h-4 w-4 text-emerald-500' />
          </CardHeader>
          <CardContent>
            <div className='text-2xl font-bold text-emerald-500'>{answeredCount}</div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
            <CardTitle className='text-sm font-medium'>{t('Closed')}</CardTitle>
            <CheckCircle2 className='h-4 w-4 text-muted-foreground' />
          </CardHeader>
          <CardContent>
            <div className='text-2xl font-bold text-muted-foreground'>{closedCount}</div>
          </CardContent>
        </Card>
      </div>

      {/* Filter and Search Bar */}
      <Card>
        <CardHeader className='py-4 px-6 border-b'>
          <div className='flex flex-wrap items-center justify-between gap-4'>
            <div className='flex flex-wrap items-center gap-2'>
              {/* Status Select */}
              <Select
                value={statusFilter}
                onValueChange={(val) => {
                  setStatusFilter(val ?? 'all')
                  setPage(1)
                }}
              >
                <SelectTrigger className='w-[130px] h-8 text-xs'>
                  <SelectValue placeholder={t('Status')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>{t('All Statuses')}</SelectItem>
                  <SelectItem value='open'>{t('Open')}</SelectItem>
                  <SelectItem value='answered'>{t('Answered')}</SelectItem>
                  <SelectItem value='closed'>{t('Closed')}</SelectItem>
                </SelectContent>
              </Select>

              {/* Category Select */}
              <Select
                value={categoryFilter}
                onValueChange={(val) => {
                  setCategoryFilter(val ?? 'all')
                  setPage(1)
                }}
              >
                <SelectTrigger className='w-[130px] h-8 text-xs'>
                  <SelectValue placeholder={t('Category')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>{t('All Categories')}</SelectItem>
                  <SelectItem value='billing'>{t('Billing')}</SelectItem>
                  <SelectItem value='technical'>{t('Technical')}</SelectItem>
                  <SelectItem value='account'>{t('Account')}</SelectItem>
                  <SelectItem value='feature_request'>{t('Feature Request')}</SelectItem>
                  <SelectItem value='other'>{t('Other')}</SelectItem>
                </SelectContent>
              </Select>

              {/* Priority Select */}
              <Select
                value={priorityFilter}
                onValueChange={(val) => {
                  setPriorityFilter(val ?? 'all')
                  setPage(1)
                }}
              >
                <SelectTrigger className='w-[120px] h-8 text-xs'>
                  <SelectValue placeholder={t('Priority')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>{t('All Priorities')}</SelectItem>
                  <SelectItem value='urgent'>{t('Urgent')}</SelectItem>
                  <SelectItem value='high'>{t('High')}</SelectItem>
                  <SelectItem value='normal'>{t('Normal')}</SelectItem>
                  <SelectItem value='low'>{t('Low')}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <form onSubmit={handleSearchSubmit} className='flex items-center gap-2'>
              <div className='relative'>
                <Search className='absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground' />
                <Input
                  type='search'
                  placeholder={t('Search by user or subject...')}
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  className='w-[200px] md:w-[260px] pl-8 h-8 text-xs'
                />
              </div>
              <Button type='submit' variant='outline' size='sm' className='h-8'>
                {t('Search')}
              </Button>
            </form>
          </div>
        </CardHeader>

        <CardContent className='p-0'>
          {selectedIds.size > 0 && (
            <div className='bg-muted/40 flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5'>
              <div className='flex items-center gap-2 text-xs font-medium'>
                <span>
                  {t('{{count}} selected', { count: selectedIds.size })}
                </span>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-7 px-2 text-xs'
                  onClick={() => setSelectedIds(new Set())}
                >
                  <X className='mr-1 h-3.5 w-3.5' />
                  {t('Clear')}
                </Button>
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='h-7 text-xs'
                  onClick={() => void handleBulkCopyUniqueIPs()}
                >
                  <Copy className='mr-1.5 h-3.5 w-3.5' />
                  {t('Copy Unique IPs')}
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='h-7 text-xs'
                  disabled={bulkStatusLoading}
                  onClick={() => void handleBulkStatus('answered')}
                >
                  {t('Mark Answered')}
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='h-7 text-xs'
                  disabled={bulkStatusLoading}
                  onClick={() => void handleBulkStatus('closed')}
                >
                  {t('Close Selected')}
                </Button>
                <Button
                  type='button'
                  variant='destructive'
                  size='sm'
                  className='h-7 text-xs'
                  onClick={() =>
                    setConfirmAction({
                      kind: 'bulk-delete',
                      ids: Array.from(selectedIds),
                    })
                  }
                >
                  <Trash2 className='mr-1.5 h-3.5 w-3.5' />
                  {t('Delete Selected')}
                </Button>
              </div>
            </div>
          )}
          {loading ? (
            <div className='flex h-48 items-center justify-center'>
              <Loader2 className='h-6 w-6 animate-spin text-muted-foreground' />
            </div>
          ) : tickets.length === 0 ? (
            <div className='flex flex-col items-center justify-center py-12 text-center text-muted-foreground'>
              <AlertCircle className='h-10 w-10 stroke-[1.5] text-muted-foreground/50 mb-2' />
              <p className='text-sm font-medium'>{t('No tickets match the selected filters')}</p>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className='w-[40px]'>
                    <Checkbox
                      checked={allPageSelected}
                      onCheckedChange={() => toggleSelectAll()}
                      aria-label={t('Select all')}
                    />
                  </TableHead>
                  <TableHead className='w-[70px]'>ID</TableHead>
                  <TableHead className='w-[180px]'>{t('User')}</TableHead>
                  <TableHead>{t('Subject')}</TableHead>
                  <TableHead className='w-[130px]'>{t('Category')}</TableHead>
                  <TableHead className='w-[100px]'>{t('Priority')}</TableHead>
                  <TableHead className='w-[150px]'>{t('Status')}</TableHead>
                  <TableHead className='w-[150px]'>{t('Last Reply')}</TableHead>
                  <TableHead className='w-[120px] text-right'>{t('Actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tickets.map((tk) => (
                  <TableRow
                    key={tk.id}
                    className={`cursor-pointer transition-colors ${
                      isLiveActive(tk)
                        ? 'border-2 border-red-500 bg-red-500/10 hover:bg-red-500/15 dark:bg-red-950/20 dark:hover:bg-red-950/30'
                        : 'hover:bg-muted/50'
                    }`}
                    onClick={() => setSelectedTicketId(tk.id)}
                  >
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        checked={selectedIds.has(tk.id)}
                        onCheckedChange={() => toggleSelectOne(tk.id)}
                        aria-label={`#${tk.id}`}
                      />
                    </TableCell>
                    <TableCell className='font-mono font-medium text-xs'>
                      <div className='flex items-center gap-1.5'>
                        <span>#{tk.id}</span>
                        {isLiveActive(tk) && (
                          <span className='inline-flex items-center rounded-full bg-red-600 px-1.5 py-0.5 text-[10px] font-semibold text-white'>
                            LIVE
                          </span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className='flex flex-col gap-0.5'>
                        <span className='font-medium text-xs'>{tk.user_name || `User #${tk.user_id}`}</span>
                        {tk.user_email && (
                          <span className='text-[11px] text-muted-foreground truncate max-w-[160px]'>
                            {tk.user_email}
                          </span>
                        )}
                        {tk.client_ip && (
                          <span className='font-mono text-[10px] text-muted-foreground'>
                            IP: {tk.client_ip}
                          </span>
                        )}
                        {tk.oauth_identities && tk.oauth_identities.length > 0 && (
                          <div className='mt-0.5 flex flex-col gap-0.5'>
                            {tk.oauth_identities.map((identity) => (
                              <span
                                key={`${identity.provider}-${identity.provider_user_id}`}
                                className='text-[10px] text-muted-foreground'
                                title={`${identity.provider}: ${identity.provider_user_id}`}
                              >
                                {identity.provider}:{' '}
                                <span className='font-mono'>
                                  {identity.provider_user_id}
                                </span>
                                {identity.username ? ` (${identity.username})` : ''}
                              </span>
                            ))}
                          </div>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className='font-medium text-sm'>
                      <div className='flex items-center gap-2'>
                        {isLiveActive(tk) && (
                          <span className='h-2 w-2 rounded-full bg-red-500 animate-pulse shrink-0' />
                        )}
                        <span>{tk.title}</span>
                      </div>
                    </TableCell>
                    <TableCell>
                      <TicketCategoryBadge category={tk.category} />
                    </TableCell>
                    <TableCell>
                      <TicketPriorityBadge priority={tk.priority} />
                    </TableCell>
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      <Select
                        value={tk.status}
                        onValueChange={(val) => {
                          if (val) void handleStatusChange(tk.id, val)
                        }}
                      >
                        <SelectTrigger className='h-7 text-xs w-[130px]'>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value='open'>{t('Open')}</SelectItem>
                          <SelectItem value='answered'>{t('Answered')}</SelectItem>
                          <SelectItem value='closed'>{t('Closed')}</SelectItem>
                        </SelectContent>
                      </Select>
                    </TableCell>
                    <TableCell className='text-xs text-muted-foreground'>
                      {dayjs(tk.last_reply_at * 1000).format('YYYY-MM-DD HH:mm')}
                    </TableCell>
                    <TableCell className='text-right' onClick={(e) => e.stopPropagation()}>
                      <div className='flex items-center justify-end gap-1'>
                        <Button
                          variant='ghost'
                          size='icon'
                          className='h-8 w-8'
                          title={t('Download Transcript')}
                          onClick={async () => {
                            try {
                              await downloadTicketTranscript(tk.id)
                            } catch {
                              toast.error(t('Failed to download transcript'))
                            }
                          }}
                        >
                          <Download className='h-4 w-4' />
                        </Button>
                        <Button
                          variant='ghost'
                          size='sm'
                          onClick={() => setSelectedTicketId(tk.id)}
                        >
                          {t('Reply')}
                        </Button>
                        {auth.user?.role !== undefined &&
                        auth.user.role >= ROLE.SUPER_ADMIN &&
                        tk.status === 'closed' ? (
                          <Button
                            variant='ghost'
                            size='icon'
                            className='h-8 w-8 text-destructive hover:bg-destructive/10'
                            title={t('Delete permanently (from the database)')}
                            onClick={() => void handlePermanentDelete(tk.id)}
                          >
                            <Trash2 className='h-4 w-4 text-destructive' />
                          </Button>
                        ) : (
                          <Button
                            variant='ghost'
                            size='icon'
                            className='h-8 w-8 text-muted-foreground hover:text-destructive'
                            title={t('Delete Ticket')}
                            onClick={() => void handleDelete(tk.id)}
                          >
                            <Trash2 className='h-4 w-4' />
                          </Button>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}

          {!loading && tickets.length > 0 && (
            <div className='flex flex-col gap-2 border-t px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between'>
              <span className='text-muted-foreground'>
                {t('Page {{page}} of {{total}} ({{count}} tickets)', {
                  page,
                  total: totalPages,
                  count: total,
                })}
              </span>
              <div className='flex flex-wrap items-center gap-2'>
                <Select
                  value={String(pageSize)}
                  onValueChange={(value) => {
                    setPageSize(Number(value))
                    setPage(1)
                  }}
                >
                  <SelectTrigger className='h-8 w-[110px] text-xs'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {[10, 20, 50, 100].map((size) => (
                      <SelectItem key={size} value={String(size)}>
                        {t('{{count}} per page', { count: size })}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  size='sm'
                  variant='outline'
                  className='h-8'
                  disabled={page <= 1}
                  onClick={() => setPage((prev) => Math.max(1, prev - 1))}
                >
                  {t('Previous')}
                </Button>
                <Button
                  size='sm'
                  variant='outline'
                  className='h-8'
                  disabled={page >= totalPages}
                  onClick={() =>
                    setPage((prev) => Math.min(totalPages, prev + 1))
                  }
                >
                  {t('Next')}
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>
        </div>
        <ConfirmDialog
          open={confirmAction !== null}
          onOpenChange={(open) => {
            if (!open) setConfirmAction(null)
          }}
          title={
            confirmAction?.kind === 'bulk-delete'
              ? t('Delete Selected Tickets')
              : confirmAction?.kind === 'permanent'
                ? t('Delete permanently (from the database)')
                : t('Delete Ticket')
          }
          desc={
            confirmAction?.kind === 'bulk-delete'
              ? t('Are you sure you want to delete {{count}} selected tickets? This cannot be undone.', {
                  count: confirmAction.ids?.length ?? 0,
                })
              : confirmAction?.kind === 'permanent'
                ? t(
                    'This ticket will be deleted from the database permanently. This cannot be undone. Continue?'
                  )
                : t('Are you sure you want to delete this ticket?')
          }
          confirmText={
            confirmAction?.kind === 'bulk-delete'
              ? t('Delete Selected')
              : confirmAction?.kind === 'permanent'
                ? t('Delete permanently (from the database)')
                : t('Delete')
          }
          destructive
          isLoading={confirmLoading}
          handleConfirm={() => void runConfirmedAction()}
        />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
