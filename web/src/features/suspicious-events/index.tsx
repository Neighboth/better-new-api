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
  ArrowLeft,
  Ban,
  Check,
  EyeOff,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldBan,
  Trash2,
  Users,
  X,
  Zap,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { cn } from '@/lib/utils'

import { BehavioralRiskCards, RiskEvidenceDialog } from './risk-evidence'

interface IPClusterAccount {
  user_id: number
  username: string
  email?: string
  status: number
  role: number
  last_seen_at: number
  seen_count: number
  ips?: string[]
}

interface IPClusterIPEntry {
  ip: string
  is_ip_banned: boolean
  account_count: number
  last_seen_at: number
}

interface IPClusterItem {
  cluster_id?: string
  ip: string
  ips?: IPClusterIPEntry[]
  account_count: number
  has_banned: boolean
  is_ip_banned?: boolean
  last_seen_at: number
  renewed_violation_count?: number
  accounts: IPClusterAccount[]
}

interface BannedIPItem {
  id: number
  ip: string
  reason: string
  banned_by: number
  banned_by_name: string
  created_at: number
}

interface IPBanAppealItem {
  id: number
  ip: string
  email: string
  message: string
  ban_reason: string
  status: 'pending' | 'approved' | 'rejected'
  reviewed_by: number
  reviewed_by_name: string
  reviewed_at: number
  created_at: number
}

type ClusterActionMode = 'quick' | 'ignore' | null

export function SuspiciousEventsPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [tab, setTab] = useState<'clusters' | 'banned_ips' | 'appeals'>(
    'clusters'
  )
  const [search, setSearch] = useState('')
  const [clusterPage, setClusterPage] = useState(1)
  const [bannedIPPage, setBannedIPPage] = useState(1)
  const [appealPage, setAppealPage] = useState(1)
  const [appealStatus, setAppealStatus] = useState('pending')

  const [actionCluster, setActionCluster] = useState<IPClusterItem | null>(null)
  const [actionMode, setActionMode] = useState<ClusterActionMode>(null)
  const [actionReason, setActionReason] = useState('')
  const [suspendReason, setSuspendReason] = useState('')
  const [banDialogOpen, setBanDialogOpen] = useState(false)
  const [banInput, setBanInput] = useState('')
  const [banReason, setBanReason] = useState('')
  const [unbanTarget, setUnbanTarget] = useState<BannedIPItem | null>(null)
  const [appealTarget, setAppealTarget] = useState<{
    appeal: IPBanAppealItem
    action: 'approve' | 'reject'
  } | null>(null)

  const clustersQuery = useQuery({
    queryKey: ['admin-suspicious-ip-clusters', clusterPage, search],
    refetchInterval: 3000,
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
      return res.data?.data ?? { items: [], total: 0, page: 1, page_size: 15 }
    },
  })

  const bannedIPsQuery = useQuery({
    queryKey: ['admin-banned-ips', bannedIPPage, search],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: {
          items: BannedIPItem[]
          total: number
          page: number
          page_size: number
        }
      }>('/api/admin/banned-ips', {
        params: {
          p: bannedIPPage,
          page_size: 20,
          search: search.trim() || undefined,
        },
      })
      return res.data?.data ?? { items: [], total: 0, page: 1, page_size: 20 }
    },
    enabled: tab === 'banned_ips',
  })

  const appealsQuery = useQuery({
    queryKey: ['admin-banned-ip-appeals', appealPage, appealStatus, search],
    queryFn: async () => {
      const res = await api.get<{
        success: boolean
        data?: {
          items: IPBanAppealItem[]
          total: number
          pending_count: number
          page: number
          page_size: number
        }
      }>('/api/admin/banned-ips/appeals', {
        params: {
          p: appealPage,
          page_size: 20,
          status: appealStatus !== 'all' ? appealStatus : undefined,
          search: search.trim() || undefined,
        },
      })
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          pending_count: 0,
          page: 1,
          page_size: 20,
        }
      )
    },
    enabled: tab === 'appeals',
  })

  const refreshAll = () => {
    void clustersQuery.refetch()
    if (tab === 'banned_ips') void bannedIPsQuery.refetch()
    if (tab === 'appeals') void appealsQuery.refetch()
  }

  const clusterActionMutation = useMutation({
    mutationFn: async (payload: {
      cluster: IPClusterItem
      action: 'quick_action' | 'ignore'
      reason: string
      suspendReason?: string
    }) => {
      const res = await api.post(
        '/api/admin/suspicious_events/ip_clusters/action',
        {
          cluster_key: payload.cluster.cluster_id,
          action: payload.action,
          reason: payload.reason,
          suspend_reason: payload.suspendReason ?? '',
          user_ids: payload.cluster.accounts.map((account) => account.user_id),
          last_seen_at: payload.cluster.last_seen_at,
        }
      )
      if (!res.data?.success) {
        throw new Error(res.data?.message || t('Failed to update cluster'))
      }
      return res.data.data as {
        suspended: number
        warned: number
        skipped: number
      }
    },
    onSuccess: (result) => {
      toast.success(
        t(
          'Cluster handled: {{suspended}} suspended, {{warned}} warned, {{skipped}} skipped',
          {
            suspended: result?.suspended ?? 0,
            warned: result?.warned ?? 0,
            skipped: result?.skipped ?? 0,
          }
        )
      )
      setActionCluster(null)
      setActionMode(null)
      setActionReason('')
      setSuspendReason('')
      void clustersQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to update cluster')
      )
    },
  })

  const banIPMutation = useMutation({
    mutationFn: async (payload: { ip: string; reason: string }) => {
      const res = await api.post('/api/admin/banned-ips', payload)
      if (!res.data?.success) {
        throw new Error(res.data?.message || t('Failed to ban IP'))
      }
      return res.data.data as { count?: number; failed?: string[] }
    },
    onSuccess: (result) => {
      toast.success(
        t('{{count}} IP address(es) banned', { count: result?.count ?? 1 })
      )
      if (result?.failed?.length) {
        toast.warning(result.failed.join(', '))
      }
      setBanDialogOpen(false)
      setBanInput('')
      setBanReason('')
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('Failed to ban IP'))
    },
  })

  const unbanIPMutation = useMutation({
    mutationFn: async (id: number) => {
      const res = await api.delete(`/api/admin/banned-ips/${id}`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || t('Failed to remove IP ban'))
      }
    },
    onSuccess: () => {
      toast.success(t('IP ban removed'))
      setUnbanTarget(null)
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to remove IP ban')
      )
    },
  })

  const appealMutation = useMutation({
    mutationFn: async (payload: {
      id: number
      action: 'approve' | 'reject'
    }) => {
      const res = await api.post(
        `/api/admin/banned-ips/appeals/${payload.id}/${payload.action}`
      )
      if (!res.data?.success) {
        throw new Error(
          res.data?.message ||
            t(
              payload.action === 'approve'
                ? 'Failed to approve appeal'
                : 'Failed to reject appeal'
            )
        )
      }
    },
    onSuccess: () => {
      toast.success(t('Appeal updated'))
      void appealsQuery.refetch()
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('Operation failed'))
    },
  })

  const clustersData = clustersQuery.data ?? {
    items: [],
    total: 0,
    page: 1,
    page_size: 15,
  }
  const bannedIPsData = bannedIPsQuery.data ?? {
    items: [],
    total: 0,
    page: 1,
    page_size: 20,
  }
  const appealsData = appealsQuery.data ?? {
    items: [],
    total: 0,
    pending_count: 0,
    page: 1,
    page_size: 20,
  }
  const clusters = clustersData.items
  const totalClusters = clustersData.total
  const totalClusterPages = Math.max(1, Math.ceil(totalClusters / 15))
  const bannedIPs = bannedIPsData.items
  const totalBannedIPs = bannedIPsData.total
  const totalBannedIPPages = Math.max(1, Math.ceil(totalBannedIPs / 20))
  const appeals = appealsData.items
  const totalAppeals = appealsData.total
  const totalAppealPages = Math.max(1, Math.ceil(totalAppeals / 20))
  const pendingAppeals = appealsData.pending_count

  const openBanDialog = (ips: string[] = []) => {
    setBanInput(ips.join('\n'))
    setBanReason('')
    setBanDialogOpen(true)
  }

  const clusterIPs = (cluster: IPClusterItem) =>
    (cluster.ips && cluster.ips.length > 0
      ? cluster.ips.map((entry) => entry.ip)
      : [cluster.ip]
    ).filter(Boolean)

  const openClusterAction = (
    cluster: IPClusterItem,
    mode: ClusterActionMode
  ) => {
    setActionCluster(cluster)
    setActionMode(mode)
    setActionReason('')
    setSuspendReason('')
  }

  const submitClusterAction = () => {
    if (!actionCluster || !actionMode) return
    const reason = actionReason.trim()
    if (!reason) {
      toast.error(t('Please enter a reason'))
      return
    }
    if (actionMode === 'quick' && !suspendReason.trim()) {
      toast.error(t('Please enter a suspension reason'))
      return
    }
    clusterActionMutation.mutate({
      cluster: actionCluster,
      action: actionMode === 'quick' ? 'quick_action' : 'ignore',
      reason,
      suspendReason: suspendReason.trim(),
    })
  }

  const statusBadge = (status: number) => {
    if (status === 4) {
      return (
        <Badge variant='destructive' className='h-5 px-1.5 text-[10px]'>
          {t('Banned')}
        </Badge>
      )
    }
    if (status === 3) {
      return (
        <Badge variant='outline' className='h-5 px-1.5 text-[10px]'>
          {t('Suspended')}
        </Badge>
      )
    }
    if (status === 2) {
      return (
        <Badge variant='outline' className='h-5 px-1.5 text-[10px]'>
          {t('Disabled')}
        </Badge>
      )
    }
    return (
      <Badge variant='secondary' className='h-5 px-1.5 text-[10px]'>
        {t('Active')}
      </Badge>
    )
  }

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Suspicious Events')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <div className='flex items-center gap-2'>
            <Button size='sm' variant='outline' onClick={() => openBanDialog()}>
              <ShieldBan className='mr-1.5 h-4 w-4' />
              {t('Ban IP')}
            </Button>
            <Button
              size='sm'
              variant='outline'
              onClick={() => void navigate({ to: '/users' })}
            >
              <ArrowLeft className='mr-1.5 h-4 w-4' />
              {t('Back to Users')}
            </Button>
            <Button size='sm' variant='outline' onClick={refreshAll}>
              <RefreshCw className='mr-1.5 h-4 w-4' />
              {t('Refresh')}
            </Button>
          </div>
        </SectionPageLayout.Actions>

        <SectionPageLayout.Content>
          <div className='space-y-4'>
            <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <Users className='h-3.5 w-3.5' />
                    {t('Linked Account Clusters')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {totalClusters}
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <Ban className='h-3.5 w-3.5' />
                    {t('Banned IPs')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {totalBannedIPs}
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <ShieldAlert className='h-3.5 w-3.5' />
                    {t('Pending Appeals')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {pendingAppeals}
                </CardContent>
              </Card>
            </div>

            <Tabs
              value={tab}
              onValueChange={(value) =>
                setTab(value as 'clusters' | 'banned_ips' | 'appeals')
              }
              className='space-y-4'
            >
              <div className='flex flex-wrap items-center justify-between gap-3'>
                <TabsList className='grid h-9 w-full grid-cols-3 gap-1 sm:w-fit'>
                  <TabsTrigger value='clusters' className='text-xs'>
                    {t('Multi-Account IP Clusters')}
                    {totalClusters > 0 ? ` (${totalClusters})` : ''}
                  </TabsTrigger>
                  <TabsTrigger value='banned_ips' className='text-xs'>
                    {t('Banned IPs')}
                  </TabsTrigger>
                  <TabsTrigger value='appeals' className='text-xs'>
                    {t('IP Appeals')}
                    {pendingAppeals > 0 ? ` (${pendingAppeals})` : ''}
                  </TabsTrigger>
                </TabsList>
                <div className='relative w-full sm:w-72'>
                  <Search className='text-muted-foreground pointer-events-none absolute top-2.5 left-2.5 h-4 w-4' />
                  <Input
                    placeholder={t('Search username, email, IP...')}
                    className='h-9 pl-8 text-xs'
                    value={search}
                    onChange={(event) => {
                      setSearch(event.target.value)
                      setClusterPage(1)
                      setBannedIPPage(1)
                      setAppealPage(1)
                    }}
                  />
                </div>
              </div>

              <TabsContent value='clusters' className='space-y-3'>
                <BehavioralRiskCards search={search} />
                {clustersQuery.isLoading && (
                  <div className='flex justify-center py-10'>
                    <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                  </div>
                )}
                {!clustersQuery.isLoading && clusters.length === 0 && (
                  <Card>
                    <CardContent className='text-muted-foreground py-10 text-center text-sm'>
                      {t('No shared multi-account IP clusters detected yet.')}
                    </CardContent>
                  </Card>
                )}
                {clusters.map((cluster) => (
                  <Card
                    key={cluster.cluster_id || cluster.ip}
                    className={cn(
                      'overflow-hidden',
                      cluster.has_banned || cluster.is_ip_banned
                        ? 'border-red-300/70 dark:border-red-900'
                        : undefined
                    )}
                  >
                    <CardHeader className='bg-muted/20 flex flex-row flex-wrap items-center justify-between gap-2 border-b px-3 py-2'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <Badge variant='secondary' className='text-[11px]'>
                          {t('{{count}} accounts', {
                            count: cluster.account_count,
                          })}
                        </Badge>
                        <Badge variant='outline' className='text-[11px]'>
                          {t('{{count}} shared IPs', {
                            count: clusterIPs(cluster).length,
                          })}
                        </Badge>
                        {(cluster.renewed_violation_count ?? 0) > 0 && (
                          <Badge
                            variant='destructive'
                            className='bg-amber-600 text-[11px] text-white'
                          >
                            {t('Renewed violation ({{count}})', {
                              count: cluster.renewed_violation_count,
                            })}
                          </Badge>
                        )}
                        {cluster.has_banned && (
                          <Badge
                            variant='outline'
                            className='border-red-500/40 text-[11px] text-red-700 dark:text-red-400'
                          >
                            {t('Includes Banned / Suspended')}
                          </Badge>
                        )}
                      </div>
                      <div className='flex items-center gap-2'>
                        <RiskEvidenceDialog
                          evidence={[
                            ...(cluster.ips ?? []).map((entry) => ({
                              label: 'Shared IP activity',
                              value: `${entry.ip} · ${entry.account_count} · ${formatTimestamp(entry.last_seen_at)}`,
                            })),
                            ...cluster.accounts.map((account) => ({
                              label: 'Account observations',
                              value: `${account.username} (#${account.user_id}) · ${account.seen_count} · ${formatTimestamp(account.last_seen_at)} · ${(account.ips ?? []).join(', ')}`,
                            })),
                          ]}
                        />
                        <span className='text-muted-foreground text-[11px]'>
                          {t('Last seen')}:{' '}
                          {formatTimestamp(cluster.last_seen_at)}
                        </span>
                        <TooltipProvider delay={200}>
                          <Tooltip>
                            <TooltipTrigger
                              render={
                                <Button
                                  size='icon'
                                  variant='outline'
                                  className='h-7 w-7'
                                  onClick={() =>
                                    openClusterAction(cluster, 'quick')
                                  }
                                >
                                  <Zap className='h-3.5 w-3.5 text-amber-600' />
                                </Button>
                              }
                            />
                            <TooltipContent>
                              {t('Quick Response')}
                            </TooltipContent>
                          </Tooltip>
                          <Tooltip>
                            <TooltipTrigger
                              render={
                                <Button
                                  size='icon'
                                  variant='outline'
                                  className='h-7 w-7'
                                  onClick={() =>
                                    openBanDialog(clusterIPs(cluster))
                                  }
                                >
                                  <ShieldBan className='h-3.5 w-3.5' />
                                </Button>
                              }
                            />
                            <TooltipContent>{t('Ban all IPs')}</TooltipContent>
                          </Tooltip>
                          <Tooltip>
                            <TooltipTrigger
                              render={
                                <Button
                                  size='icon'
                                  variant='outline'
                                  className='h-7 w-7'
                                  onClick={() =>
                                    openClusterAction(cluster, 'ignore')
                                  }
                                >
                                  <EyeOff className='h-3.5 w-3.5' />
                                </Button>
                              }
                            />
                            <TooltipContent>{t('Ignore')}</TooltipContent>
                          </Tooltip>
                        </TooltipProvider>
                      </div>
                    </CardHeader>
                    <CardContent className='space-y-2 p-3'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        {clusterIPs(cluster).map((ip) => (
                          <span
                            key={ip}
                            className='bg-muted/40 inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[11px]'
                          >
                            {ip}
                            {cluster.ips?.find((entry) => entry.ip === ip)
                              ?.is_ip_banned && (
                              <Badge
                                variant='destructive'
                                className='h-4 bg-red-600 px-1 text-[9px] text-white'
                              >
                                {t('Banned')}
                              </Badge>
                            )}
                          </span>
                        ))}
                      </div>
                      <div className='grid grid-cols-1 gap-1.5 sm:grid-cols-2 xl:grid-cols-3'>
                        {cluster.accounts.map((account) => (
                          <div
                            key={account.user_id}
                            className='bg-background flex items-center justify-between gap-2 rounded border px-2 py-1.5 text-xs'
                          >
                            <button
                              type='button'
                              className='text-primary min-w-0 truncate text-left font-mono font-medium hover:underline'
                              onClick={() =>
                                void navigate({
                                  to: '/users/$id',
                                  params: { id: String(account.user_id) },
                                })
                              }
                            >
                              {account.username} (#{account.user_id})
                            </button>
                            <div className='flex shrink-0 items-center gap-1'>
                              {statusBadge(account.status)}
                              <span className='text-muted-foreground text-[10px]'>
                                {t('{{count}}x', {
                                  count: account.seen_count,
                                })}
                              </span>
                            </div>
                          </div>
                        ))}
                      </div>
                    </CardContent>
                  </Card>
                ))}

                <div className='flex items-center justify-between text-xs'>
                  <span className='text-muted-foreground'>
                    {t('Page {{page}} of {{total}} ({{count}} clusters)', {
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
                      onClick={() => setClusterPage((page) => page - 1)}
                    >
                      {t('Previous')}
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={clusterPage >= totalClusterPages}
                      onClick={() => setClusterPage((page) => page + 1)}
                    >
                      {t('Next')}
                    </Button>
                  </div>
                </div>
              </TabsContent>

              <TabsContent value='banned_ips' className='space-y-3'>
                <Card>
                  <CardHeader className='flex flex-row items-center justify-between pb-2'>
                    <CardTitle className='text-sm font-semibold'>
                      {t('Banned IP Addresses')}
                    </CardTitle>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => openBanDialog()}
                    >
                      <Plus className='mr-1 h-3.5 w-3.5' />
                      {t('Add Banned IP')}
                    </Button>
                  </CardHeader>
                  <CardContent>
                    <p className='text-muted-foreground mb-3 text-xs'>
                      {t(
                        'Accepts single IPs, CIDR ranges such as 203.0.113.0/24, and newline/comma separated lists. Banned addresses are blocked from the entire site.'
                      )}
                    </p>
                    <div className='overflow-x-auto'>
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>{t('IP Address')}</TableHead>
                            <TableHead>{t('Reason')}</TableHead>
                            <TableHead>{t('Banned By')}</TableHead>
                            <TableHead>{t('Created at')}</TableHead>
                            <TableHead className='text-right'>
                              {t('Actions')}
                            </TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {bannedIPs.length === 0 && (
                            <TableRow>
                              <TableCell
                                colSpan={5}
                                className='text-muted-foreground py-8 text-center text-sm'
                              >
                                {t('No banned IP addresses yet.')}
                              </TableCell>
                            </TableRow>
                          )}
                          {bannedIPs.map((item) => (
                            <TableRow key={item.id} className='h-9'>
                              <TableCell className='font-mono text-xs font-medium'>
                                {item.ip}
                              </TableCell>
                              <TableCell className='max-w-md text-xs whitespace-normal'>
                                {item.reason}
                              </TableCell>
                              <TableCell className='text-xs'>
                                {item.banned_by_name || `#${item.banned_by}`}
                              </TableCell>
                              <TableCell className='text-xs whitespace-nowrap'>
                                {formatTimestamp(item.created_at)}
                              </TableCell>
                              <TableCell className='text-right'>
                                <TooltipProvider delay={200}>
                                  <Tooltip>
                                    <TooltipTrigger
                                      render={
                                        <Button
                                          size='icon'
                                          variant='ghost'
                                          className='h-7 w-7'
                                          disabled={unbanIPMutation.isPending}
                                          onClick={() => setUnbanTarget(item)}
                                        >
                                          <Trash2 className='h-3.5 w-3.5 text-red-600' />
                                        </Button>
                                      }
                                    />
                                    <TooltipContent>
                                      {t('Unban IP')}
                                    </TooltipContent>
                                  </Tooltip>
                                </TooltipProvider>
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    </div>
                    <div className='mt-3 flex items-center justify-between text-xs'>
                      <span className='text-muted-foreground'>
                        {t('Page {{page}} of {{total}} ({{count}} IPs)', {
                          page: bannedIPPage,
                          total: totalBannedIPPages,
                          count: totalBannedIPs,
                        })}
                      </span>
                      <div className='flex items-center gap-2'>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={bannedIPPage <= 1}
                          onClick={() => setBannedIPPage((page) => page - 1)}
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={bannedIPPage >= totalBannedIPPages}
                          onClick={() => setBannedIPPage((page) => page + 1)}
                        >
                          {t('Next')}
                        </Button>
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              <TabsContent value='appeals' className='space-y-3'>
                <div className='flex items-center gap-2'>
                  <Select
                    value={appealStatus}
                    onValueChange={(value) => {
                      setAppealStatus(value ?? 'pending')
                      setAppealPage(1)
                    }}
                  >
                    <SelectTrigger className='h-8 w-40 text-xs'>
                      <SelectValue placeholder={t('Status')} />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value='pending'>{t('Pending')}</SelectItem>
                      <SelectItem value='approved'>{t('Approved')}</SelectItem>
                      <SelectItem value='rejected'>{t('Rejected')}</SelectItem>
                      <SelectItem value='all'>{t('All Statuses')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <Card>
                  <CardHeader className='pb-2'>
                    <CardTitle className='text-sm font-semibold'>
                      {t('Banned IP Appeals')}
                    </CardTitle>
                  </CardHeader>
                  <CardContent>
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>{t('IP Address')}</TableHead>
                          <TableHead>{t('Email')}</TableHead>
                          <TableHead>{t('Message')}</TableHead>
                          <TableHead>{t('Status')}</TableHead>
                          <TableHead className='text-right'>
                            {t('Actions')}
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {appeals.length === 0 && (
                          <TableRow>
                            <TableCell
                              colSpan={5}
                              className='text-muted-foreground py-8 text-center text-sm'
                            >
                              {t('No appeals found.')}
                            </TableCell>
                          </TableRow>
                        )}
                        {appeals.map((appeal) => (
                          <TableRow key={appeal.id}>
                            <TableCell className='font-mono text-xs'>
                              {appeal.ip}
                            </TableCell>
                            <TableCell className='text-xs'>
                              {appeal.email}
                            </TableCell>
                            <TableCell className='max-w-sm text-xs whitespace-normal'>
                              {appeal.message}
                            </TableCell>
                            <TableCell>
                              <Badge variant='outline' className='text-[10px]'>
                                {t(appeal.status)}
                              </Badge>
                            </TableCell>
                            <TableCell className='text-right'>
                              {appeal.status === 'pending' ? (
                                <div className='flex justify-end gap-1'>
                                  <TooltipProvider delay={200}>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            className='h-7 w-7'
                                            disabled={appealMutation.isPending}
                                            onClick={() =>
                                              setAppealTarget({
                                                appeal,
                                                action: 'approve',
                                              })
                                            }
                                          >
                                            <Check className='h-3.5 w-3.5 text-emerald-600' />
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Approve appeal')}
                                      </TooltipContent>
                                    </Tooltip>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            className='h-7 w-7'
                                            disabled={appealMutation.isPending}
                                            onClick={() =>
                                              setAppealTarget({
                                                appeal,
                                                action: 'reject',
                                              })
                                            }
                                          >
                                            <X className='h-3.5 w-3.5 text-red-600' />
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Reject appeal')}
                                      </TooltipContent>
                                    </Tooltip>
                                  </TooltipProvider>
                                </div>
                              ) : (
                                <span className='text-muted-foreground text-[11px]'>
                                  {appeal.reviewed_by_name ||
                                    `#${appeal.reviewed_by}`}
                                </span>
                              )}
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                    <div className='mt-3 flex items-center justify-between text-xs'>
                      <span className='text-muted-foreground'>
                        {t('Page {{page}} of {{total}} ({{count}} appeals)', {
                          page: appealPage,
                          total: totalAppealPages,
                          count: totalAppeals,
                        })}
                      </span>
                      <div className='flex items-center gap-2'>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={appealPage <= 1}
                          onClick={() => setAppealPage((page) => page - 1)}
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={appealPage >= totalAppealPages}
                          onClick={() => setAppealPage((page) => page + 1)}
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
      </SectionPageLayout>

      <Dialog
        open={actionMode !== null}
        onOpenChange={(open) => {
          if (!open) {
            setActionMode(null)
            setActionCluster(null)
          }
        }}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>
              {actionMode === 'quick'
                ? t('Quick Response')
                : t('Ignore cluster')}
            </DialogTitle>
            <DialogDescription>
              {actionMode === 'quick'
                ? t(
                    'Suspend every account in this cluster except the most recently used one, then send an official warning to that last account. Emails are still delivered.'
                  )
                : t(
                    'Hide this cluster until the same accounts generate new activity. It returns with a renewed-violation counter.'
                  )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3 py-1'>
            <div className='space-y-1.5'>
              <Label>{t('Reason')} *</Label>
              <Textarea
                rows={3}
                value={actionReason}
                onChange={(event) => setActionReason(event.target.value)}
                placeholder={t('Describe the policy violation or reason...')}
              />
            </div>
            {actionMode === 'quick' && (
              <div className='space-y-1.5'>
                <Label>{t('Suspension reason')} *</Label>
                <Textarea
                  rows={2}
                  value={suspendReason}
                  onChange={(event) => setSuspendReason(event.target.value)}
                  placeholder={t('Reason shown to suspended accounts')}
                />
              </div>
            )}
          </div>
          <DialogFooter>
            <Button
              variant='outline'
              onClick={() => {
                setActionMode(null)
                setActionCluster(null)
              }}
            >
              {t('Cancel')}
            </Button>
            <Button
              variant={actionMode === 'quick' ? 'destructive' : 'default'}
              disabled={clusterActionMutation.isPending}
              onClick={submitClusterAction}
            >
              {clusterActionMutation.isPending && (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              )}
              {actionMode === 'quick' ? t('Suspend all but last') : t('Ignore')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={banDialogOpen} onOpenChange={setBanDialogOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('Ban IP')}</DialogTitle>
            <DialogDescription>
              {t(
                'Enter one IP or CIDR per line. Comma-separated lists and /24 ranges are accepted.'
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3 py-1'>
            <div className='space-y-1.5'>
              <Label>{t('IP address or CIDR')} *</Label>
              <Textarea
                rows={4}
                value={banInput}
                onChange={(event) => setBanInput(event.target.value)}
                placeholder={'203.0.113.7\n203.0.113.0/24'}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>{t('Reason')}</Label>
              <Input
                value={banReason}
                onChange={(event) => setBanReason(event.target.value)}
                placeholder={t('Blocked by administrator')}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setBanDialogOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button
              variant='destructive'
              disabled={banIPMutation.isPending || !banInput.trim()}
              onClick={() =>
                banIPMutation.mutate({
                  ip: banInput,
                  reason: banReason.trim(),
                })
              }
            >
              {banIPMutation.isPending && (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              )}
              {t('Ban IP')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(appealTarget)}
        onOpenChange={(open) => {
          if (!open) setAppealTarget(null)
        }}
        title={
          appealTarget?.action === 'approve'
            ? t('Approve appeal')
            : t('Reject appeal')
        }
        desc={
          appealTarget?.action === 'approve'
            ? t('Lift the ban for {{ip}} and approve this appeal?', {
                ip: appealTarget?.appeal.ip ?? '',
              })
            : t('Reject the appeal for {{ip}}?', {
                ip: appealTarget?.appeal.ip ?? '',
              })
        }
        confirmText={
          appealTarget?.action === 'approve' ? t('Approve') : t('Reject')
        }
        handleConfirm={() => {
          if (!appealTarget) return
          appealMutation.mutate({
            id: appealTarget.appeal.id,
            action: appealTarget.action,
          })
          setAppealTarget(null)
        }}
        isLoading={appealMutation.isPending}
      />

      <ConfirmDialog
        open={Boolean(unbanTarget)}
        onOpenChange={(open) => {
          if (!open) setUnbanTarget(null)
        }}
        title={t('Unban IP')}
        desc={t('Remove the ban for {{ip}}?', {
          ip: unbanTarget?.ip ?? '',
        })}
        confirmText={t('Unban IP')}
        handleConfirm={() => {
          if (unbanTarget) unbanIPMutation.mutate(unbanTarget.id)
        }}
        isLoading={unbanIPMutation.isPending}
      />
    </>
  )
}
