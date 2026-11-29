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
import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import {
  AlertTriangle,
  ArrowLeft,
  Ban,
  CheckCircle2,
  Clock,
  Eye,
  Loader2,
  Network,
  RefreshCw,
  Search,
  ShieldAlert,
  XCircle,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  UserGovernanceActionDialog,
  type GovernanceActionMode,
} from '@/features/users/components/user-governance-dialogs'
import { USER_STATUS } from '@/features/users/constants'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'

interface SuspiciousEventItem {
  id: number
  user_id: number
  username: string
  event_type: string
  severity: 'low' | 'medium' | 'high' | 'critical'
  ip: string
  related_user_ids: string
  related_usernames: string
  details: string
  status: 'open' | 'reviewed' | 'dismissed'
  created_at: number
}

interface SuspiciousSummary {
  open_count: number
  critical_count: number
  multi_account_ip_count: number
  banned_evasion_count: number
}

interface IPClusterAccount {
  user_id: number
  username: string
  status: number
  role: number
  last_seen_at: number
  seen_count: number
}

interface IPClusterItem {
  ip: string
  account_count: number
  has_banned: boolean
  last_seen_at: number
  accounts: IPClusterAccount[]
}

export function SuspiciousEventsPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [tab, setTab] = useState<'events' | 'clusters'>('events')
  const [page, setPage] = useState(1)
  const [clusterPage, setClusterPage] = useState(1)
  const [search, setSearch] = useState('')
  const [eventType, setEventType] = useState('all')
  const [severity, setSeverity] = useState('all')
  const [status, setStatus] = useState('open')

  const [govTarget, setGovTarget] = useState<{
    userId: number
    username: string
    mode: GovernanceActionMode
  } | null>(null)

  const eventsQuery = useQuery({
    queryKey: ['admin-suspicious-events', page, search, eventType, severity, status],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: {
          items: SuspiciousEventItem[]
          total: number
          page: number
          page_size: number
          summary: SuspiciousSummary
        }
      }>('/api/admin/suspicious_events', {
        params: {
          p: page,
          page_size: 20,
          search: search.trim() || undefined,
          event_type: eventType !== 'all' ? eventType : undefined,
          severity: severity !== 'all' ? severity : undefined,
          status: status !== 'all' ? status : undefined,
        },
      })
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          page: 1,
          page_size: 20,
          summary: {
            open_count: 0,
            critical_count: 0,
            multi_account_ip_count: 0,
            banned_evasion_count: 0,
          },
        }
      )
    },
  })

  const clustersQuery = useQuery({
    queryKey: ['admin-suspicious-ip-clusters', clusterPage, search],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: {
          items: IPClusterItem[]
          total: number
          page: number
          page_size: number
        }
      }>('/api/admin/suspicious_events/ip_clusters', {
        params: {
          p: clusterPage,
          page_size: 15,
          search: search.trim() || undefined,
        },
      })
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          page: 1,
          page_size: 15,
        }
      )
    },
    enabled: tab === 'clusters',
  })

  const updateStatusMutation = useMutation({
    mutationFn: async (payload: { id: number; status: 'reviewed' | 'dismissed' | 'open' }) => {
      const res = await api.put(`/api/admin/suspicious_events/${payload.id}/status`, {
        status: payload.status,
      })
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to update status')
      }
    },
    onSuccess: () => {
      toast.success(t('Event status updated'))
      void eventsQuery.refetch()
    },
    onError: () => {
      toast.error(t('Failed to update status'))
    },
  })

  const summary = eventsQuery.data?.summary ?? {
    open_count: 0,
    critical_count: 0,
    multi_account_ip_count: 0,
    banned_evasion_count: 0,
  }
  const events = eventsQuery.data?.items ?? []
  const totalEvents = eventsQuery.data?.total ?? 0
  const totalEventPages = Math.max(1, Math.ceil(totalEvents / 20))

  const clusters = clustersQuery.data?.items ?? []
  const totalClusters = clustersQuery.data?.total ?? 0
  const totalClusterPages = Math.max(1, Math.ceil(totalClusters / 15))

  const eventTypeLabel = (typ: string) => {
    switch (typ) {
      case 'banned_ip_evasion':
        return t('Banned IP Evasion')
      case 'multi_account_ip':
        return t('Multi-Account Shared IP')
      case 'rapid_signup_ip':
        return t('Rapid Multi-Signup')
      case 'violation_burst':
        return t('Policy Violation Burst')
      default:
        return typ
    }
  }

  const severityBadge = (sev: string) => {
    switch (sev) {
      case 'critical':
        return (
          <Badge variant='destructive' className='bg-red-600 text-white'>
            {t('Critical')}
          </Badge>
        )
      case 'high':
        return (
          <Badge
            variant='outline'
            className='border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-400'
          >
            {t('High')}
          </Badge>
        )
      case 'medium':
        return <Badge variant='secondary'>{t('Medium')}</Badge>
      default:
        return <Badge variant='outline'>{t('Low')}</Badge>
    }
  }

  const accountStatusBadge = (st: number) => {
    if (st === USER_STATUS.BANNED) {
      return <Badge variant='destructive'>{t('Banned')}</Badge>
    }
    if (st === USER_STATUS.SUSPENDED) {
      return (
        <Badge
          variant='outline'
          className='border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-400'
        >
          {t('Suspended')}
        </Badge>
      )
    }
    if (st === USER_STATUS.DISABLED) {
      return <Badge variant='secondary'>{t('Disabled')}</Badge>
    }
    return (
      <Badge
        variant='outline'
        className='border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
      >
        {t('Active')}
      </Badge>
    )
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        <div className='flex items-center gap-2'>
          <Button
            variant='ghost'
            size='sm'
            className='-ms-2'
            onClick={() => void navigate({ to: '/users' })}
          >
            <ArrowLeft className='h-4 w-4' />
          </Button>
          <span className='truncate'>{t('Suspicious Events')}</span>
        </div>
      </SectionPageLayout.Title>

      <SectionPageLayout.Content>
        <div className='mx-auto flex w-full max-w-6xl flex-col gap-5'>
          {/* KPI Strip */}
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Open Alerts')}
                </CardTitle>
              </CardHeader>
              <CardContent className='pt-0'>
                <div className='text-2xl font-semibold tabular-nums'>
                  {summary.open_count}
                </div>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-xs font-medium text-red-600 dark:text-red-400'>
                  {t('Critical Alerts')}
                </CardTitle>
              </CardHeader>
              <CardContent className='pt-0'>
                <div className='text-2xl font-semibold text-red-600 tabular-nums dark:text-red-400'>
                  {summary.critical_count}
                </div>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Shared Multi-Account IPs')}
                </CardTitle>
              </CardHeader>
              <CardContent className='pt-0'>
                <div className='text-2xl font-semibold tabular-nums'>
                  {summary.multi_account_ip_count}
                </div>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Banned IP Evasions')}
                </CardTitle>
              </CardHeader>
              <CardContent className='pt-0'>
                <div className='text-2xl font-semibold text-amber-600 tabular-nums dark:text-amber-400'>
                  {summary.banned_evasion_count}
                </div>
              </CardContent>
            </Card>
          </div>

          <Tabs
            value={tab}
            onValueChange={(v) => setTab(v as 'events' | 'clusters')}
            className='space-y-4'
          >
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <TabsList>
                <TabsTrigger value='events'>
                  <ShieldAlert className='mr-1.5 h-3.5 w-3.5' />
                  {t('Security Events')}
                </TabsTrigger>
                <TabsTrigger value='clusters'>
                  <Network className='mr-1.5 h-3.5 w-3.5' />
                  {t('Multi-Account IP Clusters')}
                </TabsTrigger>
              </TabsList>

              <div className='flex flex-wrap items-center gap-2'>
                <div className='relative'>
                  <Search className='text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2' />
                  <Input
                    className='h-8 w-52 pl-8 text-xs'
                    placeholder={t('Search username or IP...')}
                    value={search}
                    onChange={(e) => {
                      setSearch(e.target.value)
                      setPage(1)
                      setClusterPage(1)
                    }}
                  />
                </div>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => {
                    void eventsQuery.refetch()
                    if (tab === 'clusters') void clustersQuery.refetch()
                  }}
                >
                  <RefreshCw className='h-3.5 w-3.5' />
                </Button>
              </div>
            </div>

            <TabsContent value='events' className='space-y-4'>
              <Card>
                <CardHeader className='flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between'>
                  <CardTitle className='text-sm font-semibold'>
                    {t('Suspicious Activity Feed')}
                  </CardTitle>
                  <div className='flex flex-wrap items-center gap-2'>
                    <Select
                      value={eventType}
                      onValueChange={(v) => {
                        setEventType(v ?? 'all')
                        setPage(1)
                      }}
                    >
                      <SelectTrigger className='h-8 w-44 text-xs'>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='all'>{t('All Event Types')}</SelectItem>
                        <SelectItem value='banned_ip_evasion'>
                          {t('Banned IP Evasion')}
                        </SelectItem>
                        <SelectItem value='multi_account_ip'>
                          {t('Multi-Account Shared IP')}
                        </SelectItem>
                        <SelectItem value='rapid_signup_ip'>
                          {t('Rapid Multi-Signup')}
                        </SelectItem>
                        <SelectItem value='violation_burst'>
                          {t('Policy Violation Burst')}
                        </SelectItem>
                      </SelectContent>
                    </Select>

                    <Select
                      value={severity}
                      onValueChange={(v) => {
                        setSeverity(v ?? 'all')
                        setPage(1)
                      }}
                    >
                      <SelectTrigger className='h-8 w-32 text-xs'>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='all'>{t('All Severities')}</SelectItem>
                        <SelectItem value='critical'>{t('Critical')}</SelectItem>
                        <SelectItem value='high'>{t('High')}</SelectItem>
                        <SelectItem value='medium'>{t('Medium')}</SelectItem>
                        <SelectItem value='low'>{t('Low')}</SelectItem>
                      </SelectContent>
                    </Select>

                    <Select
                      value={status}
                      onValueChange={(v) => {
                        setStatus(v ?? 'open')
                        setPage(1)
                      }}
                    >
                      <SelectTrigger className='h-8 w-32 text-xs'>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='all'>{t('All Statuses')}</SelectItem>
                        <SelectItem value='open'>{t('Open')}</SelectItem>
                        <SelectItem value='reviewed'>{t('Reviewed')}</SelectItem>
                        <SelectItem value='dismissed'>{t('Dismissed')}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </CardHeader>
                <CardContent>
                  <div className='overflow-x-auto'>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('Time')}</TableHead>
                          <TableHead>{t('Severity')}</TableHead>
                          <TableHead>{t('Event')}</TableHead>
                          <TableHead>{t('User')}</TableHead>
                          <TableHead>{t('IP Address')}</TableHead>
                          <TableHead>{t('Details & Linked Accounts')}</TableHead>
                          <TableHead className='text-right'>{t('Actions')}</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {eventsQuery.isLoading ? (
                          <TableRow>
                            <TableCell colSpan={7} className='py-8 text-center'>
                              <Loader2 className='text-muted-foreground mx-auto h-5 w-5 animate-spin' />
                            </TableCell>
                          </TableRow>
                        ) : events.length === 0 ? (
                          <TableRow>
                            <TableCell
                              colSpan={7}
                              className='text-muted-foreground py-8 text-center text-sm'
                            >
                              {t('No suspicious events matching the selected filters.')}
                            </TableCell>
                          </TableRow>
                        ) : (
                          events.map((ev) => (
                            <TableRow key={ev.id}>
                              <TableCell className='text-xs whitespace-nowrap'>
                                {formatTimestamp(ev.created_at)}
                              </TableCell>
                              <TableCell>{severityBadge(ev.severity)}</TableCell>
                              <TableCell className='text-xs font-medium whitespace-nowrap'>
                                {eventTypeLabel(ev.event_type)}
                              </TableCell>
                              <TableCell className='font-mono text-xs'>
                                <button
                                  type='button'
                                  className='text-primary hover:underline'
                                  onClick={() =>
                                    void navigate({
                                      to: '/users/$id',
                                      params: { id: String(ev.user_id) },
                                    })
                                  }
                                >
                                  {ev.username} (#{ev.user_id})
                                </button>
                              </TableCell>
                              <TableCell className='font-mono text-xs'>
                                {ev.ip || '-'}
                              </TableCell>
                              <TableCell className='max-w-sm text-xs'>
                                <div className='leading-snug'>{ev.details}</div>
                                {ev.related_usernames && (
                                  <div className='text-muted-foreground mt-0.5 text-[11px]'>
                                    {t('Linked')}: {ev.related_usernames}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className='text-right'>
                                <div className='flex items-center justify-end gap-1'>
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    className='h-7 w-7'
                                    title={t('User details')}
                                    onClick={() =>
                                      void navigate({
                                        to: '/users/$id',
                                        params: { id: String(ev.user_id) },
                                      })
                                    }
                                  >
                                    <Eye className='h-3.5 w-3.5' />
                                  </Button>
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    className='h-7 w-7 text-amber-600'
                                    title={t('Send Warning')}
                                    onClick={() =>
                                      setGovTarget({
                                        userId: ev.user_id,
                                        username: ev.username,
                                        mode: 'warn',
                                      })
                                    }
                                  >
                                    <AlertTriangle className='h-3.5 w-3.5' />
                                  </Button>
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    className='h-7 w-7 text-amber-600'
                                    title={t('Suspend User')}
                                    onClick={() =>
                                      setGovTarget({
                                        userId: ev.user_id,
                                        username: ev.username,
                                        mode: 'suspend',
                                      })
                                    }
                                  >
                                    <Clock className='h-3.5 w-3.5' />
                                  </Button>
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    className='text-destructive h-7 w-7'
                                    title={t('Ban User')}
                                    onClick={() =>
                                      setGovTarget({
                                        userId: ev.user_id,
                                        username: ev.username,
                                        mode: 'ban',
                                      })
                                    }
                                  >
                                    <Ban className='h-3.5 w-3.5' />
                                  </Button>
                                  {ev.status === 'open' && (
                                    <>
                                      <Button
                                        variant='ghost'
                                        size='icon'
                                        className='h-7 w-7 text-emerald-600'
                                        title={t('Mark Reviewed')}
                                        onClick={() =>
                                          updateStatusMutation.mutate({
                                            id: ev.id,
                                            status: 'reviewed',
                                          })
                                        }
                                      >
                                        <CheckCircle2 className='h-3.5 w-3.5' />
                                      </Button>
                                      <Button
                                        variant='ghost'
                                        size='icon'
                                        className='text-muted-foreground h-7 w-7'
                                        title={t('Dismiss')}
                                        onClick={() =>
                                          updateStatusMutation.mutate({
                                            id: ev.id,
                                            status: 'dismissed',
                                          })
                                        }
                                      >
                                        <XCircle className='h-3.5 w-3.5' />
                                      </Button>
                                    </>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </div>

                  {/* Pagination */}
                  <div className='mt-4 flex items-center justify-between text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Page {{page}} of {{total}} ({{count}} events)', {
                        page,
                        total: totalEventPages,
                        count: totalEvents,
                      })}
                    </span>
                    <div className='flex items-center gap-2'>
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={page <= 1}
                        onClick={() => setPage((p) => Math.max(1, p - 1))}
                      >
                        {t('Previous')}
                      </Button>
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={page >= totalEventPages}
                        onClick={() => setPage((p) => Math.min(totalEventPages, p + 1))}
                      >
                        {t('Next')}
                      </Button>
                    </div>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>

            <TabsContent value='clusters' className='space-y-4'>
              <Card>
                <CardHeader className='pb-3'>
                  <CardTitle className='text-sm font-semibold'>
                    {t('IP Addresses Shared by Multiple Accounts')}
                  </CardTitle>
                </CardHeader>
                <CardContent>
                  {clustersQuery.isLoading ? (
                    <div className='flex justify-center py-8'>
                      <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                    </div>
                  ) : clusters.length === 0 ? (
                    <p className='text-muted-foreground py-8 text-center text-sm'>
                      {t('No shared multi-account IP clusters detected yet.')}
                    </p>
                  ) : (
                    <div className='space-y-3'>
                      {clusters.map((cluster) => (
                        <div
                          key={cluster.ip}
                          className='bg-muted/20 space-y-2.5 rounded-lg border p-3.5'
                        >
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <div className='flex items-center gap-2'>
                              <span className='font-mono text-sm font-semibold'>
                                {cluster.ip}
                              </span>
                              <Badge variant='secondary'>
                                {t('{{count}} accounts', {
                                  count: cluster.account_count,
                                })}
                              </Badge>
                              {cluster.has_banned && (
                                <Badge
                                  variant='destructive'
                                  className='bg-red-600 text-white'
                                >
                                  {t('Includes Banned / Suspended')}
                                </Badge>
                              )}
                            </div>
                            <span className='text-muted-foreground text-xs'>
                              {t('Last seen')}: {formatTimestamp(cluster.last_seen_at)}
                            </span>
                          </div>
                          <div className='grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                            {cluster.accounts.map((acc) => (
                              <div
                                key={`${cluster.ip}-${acc.user_id}`}
                                className='bg-background flex items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs'
                              >
                                <div className='min-w-0 space-y-0.5'>
                                  <button
                                    type='button'
                                    className='text-primary block truncate font-mono font-medium hover:underline'
                                    onClick={() =>
                                      void navigate({
                                        to: '/users/$id',
                                        params: { id: String(acc.user_id) },
                                      })
                                    }
                                  >
                                    {acc.username} (#{acc.user_id})
                                  </button>
                                  <div className='text-muted-foreground text-[10px]'>
                                    {t('Seen {{count}}x', { count: acc.seen_count })}
                                  </div>
                                </div>
                                <div className='flex shrink-0 items-center gap-1'>
                                  {accountStatusBadge(acc.status)}
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    className='text-destructive h-6 w-6'
                                    title={t('Ban User')}
                                    onClick={() =>
                                      setGovTarget({
                                        userId: acc.user_id,
                                        username: acc.username,
                                        mode: 'ban',
                                      })
                                    }
                                  >
                                    <Ban className='h-3 w-3' />
                                  </Button>
                                </div>
                              </div>
                            ))}
                          </div>
                        </div>
                      ))}
                    </div>
                  )}

                  <div className='mt-4 flex items-center justify-between text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Page {{page}} of {{total}} ({{count}} IP clusters)', {
                        page: clusterPage,
                        total: totalClusterPages,
                        count: totalClusters,
                      })}
                    </span>
                    <div className='flex items-center gap-2'>
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={clusterPage <= 1}
                        onClick={() => setClusterPage((p) => Math.max(1, p - 1))}
                      >
                        {t('Previous')}
                      </Button>
                      <Button
                        size='sm'
                        variant='outline'
                        disabled={clusterPage >= totalClusterPages}
                        onClick={() =>
                          setClusterPage((p) => Math.min(totalClusterPages, p + 1))
                        }
                      >
                        {t('Next')}
                      </Button>
                    </div>
                  </div>
                </CardContent>
              </Card>
            </TabsContent>
          </Tabs>
        </div>
      </SectionPageLayout.Content>

      {govTarget && (
        <UserGovernanceActionDialog
          open={Boolean(govTarget)}
          mode={govTarget.mode}
          userId={govTarget.userId}
          username={govTarget.username}
          onOpenChange={(open) => {
            if (!open) setGovTarget(null)
          }}
          onSuccess={() => {
            void eventsQuery.refetch()
            if (tab === 'clusters') void clustersQuery.refetch()
          }}
        />
      )}
    </SectionPageLayout>
  )
}
