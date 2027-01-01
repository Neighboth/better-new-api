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
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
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
import {
  TicketCategoryBadge,
  TicketPriorityBadge,
} from '@/features/tickets/components/ticket-badges'
import { TicketDetailView } from '@/features/tickets/components/ticket-detail-view'
import type { Ticket } from '@/features/tickets/types'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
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
  const [submittedSearch, setSubmittedSearch] = useState('')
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
  const listRequestRef = useRef<AbortController | null>(null)

  const isLiveActive = (tk: {
    is_live_support?: boolean
    last_reply_at?: number
    created_at?: number
  }) => {
    if (!tk.is_live_support) return false
    const lastTime = tk.last_reply_at || tk.created_at || 0
    const now = Math.floor(Date.now() / 1000)
    return now - lastTime <= 600
  }

  const fetchTickets = useCallback(
    async (
      targetPage = page,
      targetPageSize = pageSize,
      options?: { silent?: boolean }
    ) => {
      const silent = Boolean(options?.silent)
      if (silent && listRequestRef.current) return
      listRequestRef.current?.abort()
      const controller = new AbortController()
      listRequestRef.current = controller
      try {
        if (!silent) setLoading(true)
        const res = await adminGetAllTickets(
          {
            status: statusFilter === 'all' ? undefined : statusFilter,
            category: categoryFilter === 'all' ? undefined : categoryFilter,
            priority: priorityFilter === 'all' ? undefined : priorityFilter,
            search: submittedSearch || undefined,
            page: targetPage,
            pageSize: targetPageSize,
          },
          { silent, signal: controller.signal }
        )
        if (listRequestRef.current !== controller || controller.signal.aborted) {
          return
        }
        if (res.success && res.data) {
          const sorted = [...(res.data.items || [])].sort((a, b) => {
            const aLive = isLiveActive(a)
            const bLive = isLiveActive(b)
            if (aLive && !bLive) return -1
            if (!aLive && bLive) return 1
            return (
              (b.last_reply_at || b.created_at || 0) -
              (a.last_reply_at || a.created_at || 0)
            )
          })
          setTickets(sorted)
          setTotal(res.data.total || 0)
        } else if (!silent) {
          toast.error(res.message || t('Failed to load tickets'))
        }
      } catch {
        if (!silent && !controller.signal.aborted) {
          toast.error(t('Failed to load tickets'))
        }
      } finally {
        if (listRequestRef.current === controller) {
          listRequestRef.current = null
          setLoading(false)
        }
      }
    },
    [
      categoryFilter,
      page,
      pageSize,
      priorityFilter,
      statusFilter,
      submittedSearch,
      t,
    ]
  )

  useEffect(() => {
    setSelectedIds(new Set())
    void fetchTickets(page, pageSize)
    return () => {
      listRequestRef.current?.abort()
      listRequestRef.current = null
    }
  }, [fetchTickets, page, pageSize])

  useEffect(() => {
    if (selectedTicketId !== null) return
    const timer = setInterval(() => {
      void fetchTickets(page, pageSize, { silent: true })
    }, 3000)
    return () => clearInterval(timer)
  }, [fetchTickets, page, pageSize, selectedTicketId])

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const nextSearch = search.trim()
    setSubmittedSearch(nextSearch)
    if (page === 1 && nextSearch === submittedSearch) {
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
            tk.id === ticketId
              ? { ...tk, status: newStatus as Ticket['status'] }
              : tk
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
    const uniqueIPs = [
      ...new Set(
        selectedTickets
          .map((tk) => (tk.client_ip || '').trim())
          .filter((ip) => ip.length > 0)
      ),
    ]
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
    const ids = [...selectedIds]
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
      const targetId = confirmAction.id
      if (targetId === undefined) return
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
          isAdminView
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
  const statusOptions = [
    { value: 'open', label: t('Open') },
    { value: 'answered', label: t('Answered') },
    { value: 'waiting_user', label: t('Waiting for User') },
    { value: 'closed', label: t('Closed') },
  ]
  const statusFilterOptions = [
    { value: 'all', label: t('All Statuses') },
    ...statusOptions,
  ]
  const categoryOptions = [
    { value: 'all', label: t('All Categories') },
    { value: 'billing', label: t('Billing') },
    { value: 'technical', label: t('Technical') },
    { value: 'account', label: t('Account') },
    { value: 'feature_request', label: t('Feature Request') },
    { value: 'other', label: t('Other') },
  ]
  const priorityOptions = [
    { value: 'all', label: t('All Priorities') },
    { value: 'urgent', label: t('Urgent') },
    { value: 'high', label: t('High') },
    { value: 'normal', label: t('Normal') },
    { value: 'low', label: t('Low') },
  ]
  const pageSizeOptions = [10, 20, 50, 100].map((size) => ({
    value: String(size),
    label: t('{{count}} per page', { count: size }),
  }))
  let confirmationTitle = t('Delete Ticket')
  let confirmationDescription = t(
    'Are you sure you want to delete this ticket?'
  )
  let confirmationText = t('Delete')
  if (confirmAction?.kind === 'bulk-delete') {
    confirmationTitle = t('Delete Selected Tickets')
    confirmationDescription = t(
      'Are you sure you want to delete {{count}} selected tickets? This cannot be undone.',
      { count: confirmAction.ids?.length ?? 0 }
    )
    confirmationText = t('Delete Selected')
  } else if (confirmAction?.kind === 'permanent') {
    confirmationTitle = t('Delete permanently (from the database)')
    confirmationDescription = t(
      'This ticket will be deleted from the database permanently. This cannot be undone. Continue?'
    )
    confirmationText = t('Delete permanently (from the database)')
  }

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
                <CardTitle className='text-sm font-medium'>
                  {t('Total Tickets')}
                </CardTitle>
                <MessageSquare className='text-muted-foreground h-4 w-4' />
              </CardHeader>
              <CardContent>
                <div className='text-2xl font-bold'>{total}</div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-sm font-medium'>
                  {t('Open / Unanswered')}
                </CardTitle>
                <Clock className='h-4 w-4 text-amber-500' />
              </CardHeader>
              <CardContent>
                <div className='text-2xl font-bold text-amber-500'>
                  {openCount}
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-sm font-medium'>
                  {t('Answered')}
                </CardTitle>
                <Headphones className='h-4 w-4 text-emerald-500' />
              </CardHeader>
              <CardContent>
                <div className='text-2xl font-bold text-emerald-500'>
                  {answeredCount}
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                <CardTitle className='text-sm font-medium'>
                  {t('Closed')}
                </CardTitle>
                <CheckCircle2 className='text-muted-foreground h-4 w-4' />
              </CardHeader>
              <CardContent>
                <div className='text-muted-foreground text-2xl font-bold'>
                  {closedCount}
                </div>
              </CardContent>
            </Card>
          </div>

          {/* Filter and Search Bar */}
          <Card>
            <CardHeader className='border-b px-6 py-4'>
              <div className='flex flex-wrap items-center justify-between gap-4'>
                <div className='flex flex-wrap items-center gap-2'>
                  {/* Status Select */}
                  <Select
                    items={statusFilterOptions}
                    value={statusFilter}
                    onValueChange={(val) => {
                      setStatusFilter(val ?? 'all')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger
                      aria-label={t('Status')}
                      className='h-8 w-[130px] text-xs'
                    >
                      <SelectValue placeholder={t('Status')} />
                    </SelectTrigger>
                    <SelectContent>
                      {statusFilterOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>

                  {/* Category Select */}
                  <Select
                    items={categoryOptions}
                    value={categoryFilter}
                    onValueChange={(val) => {
                      setCategoryFilter(val ?? 'all')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger
                      aria-label={t('Category')}
                      className='h-8 w-[130px] text-xs'
                    >
                      <SelectValue placeholder={t('Category')} />
                    </SelectTrigger>
                    <SelectContent>
                      {categoryOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>

                  {/* Priority Select */}
                  <Select
                    items={priorityOptions}
                    value={priorityFilter}
                    onValueChange={(val) => {
                      setPriorityFilter(val ?? 'all')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger
                      aria-label={t('Priority')}
                      className='h-8 w-[120px] text-xs'
                    >
                      <SelectValue placeholder={t('Priority')} />
                    </SelectTrigger>
                    <SelectContent>
                      {priorityOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <form
                  onSubmit={handleSearchSubmit}
                  className='flex items-center gap-2'
                >
                  <div className='relative'>
                    <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
                    <Input
                      type='search'
                      placeholder={t('Search by user or subject...')}
                      value={search}
                      onChange={(e) => setSearch(e.target.value)}
                      className='h-8 w-[200px] pl-8 text-xs md:w-[260px]'
                    />
                  </div>
                  <Button
                    type='submit'
                    variant='outline'
                    size='sm'
                    className='h-8'
                  >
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
                          ids: [...selectedIds],
                        })
                      }
                    >
                      <Trash2 className='mr-1.5 h-3.5 w-3.5' />
                      {t('Delete Selected')}
                    </Button>
                  </div>
                </div>
              )}
              {loading && (
                <div className='flex h-48 items-center justify-center'>
                  <Loader2 className='text-muted-foreground h-6 w-6 animate-spin' />
                </div>
              )}
              {!loading && tickets.length === 0 && (
                <div className='text-muted-foreground flex flex-col items-center justify-center py-12 text-center'>
                  <AlertCircle className='text-muted-foreground/50 mb-2 h-10 w-10 stroke-[1.5]' />
                  <p className='text-sm font-medium'>
                    {t('No tickets match the selected filters')}
                  </p>
                </div>
              )}
              {!loading && tickets.length > 0 && (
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
                      <TableHead className='w-[130px]'>
                        {t('Category')}
                      </TableHead>
                      <TableHead className='w-[100px]'>
                        {t('Priority')}
                      </TableHead>
                      <TableHead className='w-[150px]'>{t('Status')}</TableHead>
                      <TableHead className='w-[150px]'>
                        {t('Last Reply')}
                      </TableHead>
                      <TableHead className='w-[120px] text-right'>
                        {t('Actions')}
                      </TableHead>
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
                        <TableCell className='font-mono text-xs font-medium'>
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
                          {(() => {
                            const firstOAuth = tk.oauth_identities?.[0]
                            let displayName = tk.user_name ?? ''
                            if (!displayName) {
                              displayName = tk.is_guest
                                ? t('Guest')
                                : `User #${tk.user_id}`
                            }
                            let subLine = ''
                            if (tk.user_email) {
                              subLine = tk.user_email
                            } else if (firstOAuth) {
                              subLine = `${firstOAuth.provider}: ${firstOAuth.username || firstOAuth.provider_user_id}`
                            } else if (tk.guest_contact) {
                              subLine = tk.guest_contact
                            } else if (tk.client_ip) {
                              subLine = `IP: ${tk.client_ip}`
                            }
                            return (
                              <div className='flex flex-col gap-0.5'>
                                <span className='text-xs font-medium'>
                                  {displayName}
                                </span>
                                {subLine && (
                                  <span className='text-muted-foreground max-w-[180px] truncate text-[11px]'>
                                    {subLine}
                                  </span>
                                )}
                              </div>
                            )
                          })()}
                        </TableCell>
                        <TableCell className='text-sm font-medium'>
                          <div className='flex items-center gap-2'>
                            {isLiveActive(tk) && (
                              <span className='h-2 w-2 shrink-0 animate-pulse rounded-full bg-red-500' />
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
                            items={statusOptions}
                            value={tk.status}
                            onValueChange={(val) => {
                              if (val) void handleStatusChange(tk.id, val)
                            }}
                          >
                            <SelectTrigger
                              aria-label={`${t('Status')} #${tk.id}`}
                              className='h-7 w-[130px] text-xs'
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent
                              side='bottom'
                              align='start'
                              alignItemWithTrigger={false}
                              sideOffset={4}
                            >
                              {statusOptions.map((option) => (
                                <SelectItem
                                  key={option.value}
                                  value={option.value}
                                >
                                  {option.label}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </TableCell>
                        <TableCell className='text-muted-foreground text-xs'>
                          {dayjs(tk.last_reply_at * 1000).format(
                            'YYYY-MM-DD HH:mm'
                          )}
                        </TableCell>
                        <TableCell
                          className='text-right'
                          onClick={(e) => e.stopPropagation()}
                        >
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
                                  toast.error(
                                    t('Failed to download transcript')
                                  )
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
                                className='text-destructive hover:bg-destructive/10 h-8 w-8'
                                title={t(
                                  'Delete permanently (from the database)'
                                )}
                                onClick={() =>
                                  void handlePermanentDelete(tk.id)
                                }
                              >
                                <Trash2 className='text-destructive h-4 w-4' />
                              </Button>
                            ) : (
                              <Button
                                variant='ghost'
                                size='icon'
                                className='text-muted-foreground hover:text-destructive h-8 w-8'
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
                      items={pageSizeOptions}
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
                        {pageSizeOptions.map((option) => (
                          <SelectItem key={option.value} value={option.value}>
                            {option.label}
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
          title={confirmationTitle}
          desc={confirmationDescription}
          confirmText={confirmationText}
          destructive
          isLoading={confirmLoading}
          handleConfirm={() => void runConfirmedAction()}
        />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
