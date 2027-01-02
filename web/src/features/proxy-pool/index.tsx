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
  CheckCircle2,
  Cloud,
  Copy,
  Eye,
  FileText,
  Gauge,
  Info,
  Loader2,
  Pencil,
  Plus,
  Power,
  PowerOff,
  RefreshCw,
  Shield,
  Trash2,
  Undo2,
  Upload,
  Waypoints,
  ListChecks,
  X,
} from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip as ChartTooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DISABLED_ROW_DESKTOP } from '@/components/data-table'
import { SectionPageLayout } from '@/components/layout'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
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
import { Switch } from '@/components/ui/switch'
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
import { formatTimestampRelative } from '@/lib/format'
import { getLocalizedServerErrorMessage } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import {
  assignChannelPsiphon,
  assignProxiesEvenly,
  assignProxiesManual,
  batchCreateProxies,
  clearAllProxyEvents,
  clearChannelProxyEvents,
  clearAssignments,
  createProxy,
  deleteAllProxies,
  deleteProxy,
  batchDeleteProxies,
  getChannelDetail,
  getProxyDetail,
  getPublicProxyLists,
  listChannels,
  listProxies,
  rebalanceAllChannels,
  refreshVPNGateFeed,
  rotateChannelPsiphon,
  testProxy,
  unassignProxy,
  updateProxy,
  type ProxyPoolChannel,
  type ProxyPoolProxy,
} from './api'
import { PublicProxyLists } from './components/public-proxy-lists'

function getProxyProtocol(proxy: {
  is_cf_worker?: boolean
  proxy_protocol?: string
}): string {
  if (proxy.is_cf_worker) return 'Worker'
  const protocol = proxy.proxy_protocol?.toLowerCase()
  if (protocol === 'socks5h') return 'Socks5H'
  if (protocol === 'socks5') return 'Socks5'
  if (protocol === 'socks4' || protocol === 'socks4a') return 'Socks4'
  if (protocol === 'https') return 'HTTPS'
  if (protocol === 'http') return 'HTTP'
  return ''
}

type ProxyFormState = {
  id?: number
  name: string
  url: string
  enabled: boolean
}

const EMPTY_FORM: ProxyFormState = { name: '', url: '', enabled: true }

function connectedPsiphonTunnels(
  status: string | undefined,
  count: number | undefined
): number {
  if (status !== 'connected') return 0
  return count ?? 0
}

export function ProxyPool() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [dialogOpen, setDialogOpen] = useState(false)
  const [form, setForm] = useState<ProxyFormState>(EMPTY_FORM)
  const [deleteTarget, setDeleteTarget] = useState<ProxyPoolProxy | null>(null)
  const [clearTarget, setClearTarget] = useState<ProxyPoolChannel | null>(null)
  const [testingId, setTestingId] = useState<number | null>(null)
  const [detailTarget, setDetailTarget] = useState<ProxyPoolProxy | null>(null)

  const [proxyTab, setProxyTab] = useState<'line' | 'cloudflare' | 'bulk'>(
    'line'
  )
  const [cfAccountId, setCfAccountId] = useState('')
  const [cfApiToken, setCfApiToken] = useState('')
  const [cfWorkerName, setCfWorkerName] = useState('better-api-proxy')
  const [cfDeploying, setCfDeploying] = useState(false)

  const [bulkBaseName, setBulkBaseName] = useState('Proxy')
  const [bulkText, setBulkText] = useState('')
  const [bulkEnabled, setBulkEnabled] = useState(true)
  const [isBulkSaving, setIsBulkSaving] = useState(false)
  const [bulkProgress, setBulkProgress] = useState<{
    done: number
    total: number
  } | null>(null)
  const [bulkFileName, setBulkFileName] = useState<string | null>(null)
  const [bulkFileLines, setBulkFileLines] = useState<string[] | null>(null)
  const [togglingProxyId, setTogglingProxyId] = useState<number | null>(null)
  const [currentPage, setCurrentPage] = useState(1)
  const pageSize = 20

  const [selectedProxyIds, setSelectedProxyIds] = useState<number[]>([])
  const [batchNameDialogOpen, setBatchNameDialogOpen] = useState(false)
  const [batchNameValue, setBatchNameValue] = useState('')
  const [batchDeleteDialogOpen, setBatchDeleteDialogOpen] = useState(false)
  const [deleteAllOpen, setDeleteAllOpen] = useState(false)
  const [manualAssignTarget, setManualAssignTarget] = useState<number | null>(
    null
  )
  const [isBatchTesting, setIsBatchTesting] = useState(false)
  const [isBatchRenaming, setIsBatchRenaming] = useState(false)
  const [isBatchDeleting, setIsBatchDeleting] = useState(false)

  const showSkippedCheck = (seconds?: number, message?: string) => {
    if (seconds && seconds > 0 && !message) {
      toast.error(t('Proxy could not be tested'))
      return
    }
    toast.error(message?.trim() || t('Proxy could not be tested'))
  }

  const handleBatchTest = async () => {
    if (selectedProxyIds.length === 0) return
    setIsBatchTesting(true)
    let okCount = 0
    let failCount = 0
    try {
      for (const id of selectedProxyIds) {
        const res = await testProxy(id)
        if (!res.success || !res.data) {
          toast.error(res.message || t('Proxy could not be tested'))
          return
        }
        if (res.data.skipped) {
          showSkippedCheck(res.data.retry_after, res.data.error)
          return
        }
        if (res.data.ok) okCount++
        else failCount++
      }
      toast.success(
        t('Batch test completed: {{ok}} succeeded, {{fail}} failed', {
          ok: okCount,
          fail: failCount,
        })
      )
    } catch (error) {
      toast.error(
        getLocalizedServerErrorMessage(error, t) ||
          t('Proxy could not be tested')
      )
    } finally {
      invalidateAll()
      setIsBatchTesting(false)
    }
  }

  const handleBatchRename = async () => {
    const baseName = batchNameValue.trim()
    if (!baseName) {
      toast.error(t('Please enter a name'))
      return
    }
    setIsBatchRenaming(true)
    try {
      await Promise.all(
        selectedProxyIds.map(async (id, idx) => {
          const name =
            selectedProxyIds.length > 1 ? `${baseName} ${idx + 1}` : baseName
          await updateProxy(id, { name })
        })
      )
      toast.success(
        t('Renamed {{count}} proxies', { count: selectedProxyIds.length })
      )
      setBatchNameDialogOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['proxy-pool-proxies'] })
    } catch {
      toast.error(t('Failed to rename proxies'))
    } finally {
      setIsBatchRenaming(false)
    }
  }

  const handleBatchDelete = async () => {
    if (selectedProxyIds.length === 0) return
    setIsBatchDeleting(true)
    try {
      const res = await batchDeleteProxies(selectedProxyIds)
      if (!res.success) {
        throw new Error(res.message || 'delete failed')
      }
      toast.success(
        t('Deleted {{count}} proxies', {
          count: res.data?.deleted ?? selectedProxyIds.length,
        })
      )
      setSelectedProxyIds([])
      setBatchDeleteDialogOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['proxy-pool-proxies'] })
      void queryClient.invalidateQueries({ queryKey: ['proxy-pool-channels'] })
    } catch {
      toast.error(t('Failed to delete proxies'))
    } finally {
      setIsBatchDeleting(false)
    }
  }

  const copyWorkerScript = async () => {
    try {
      const res = await api.get('/api/proxy-pool/cloudflare-script')
      const script = res.data?.data?.script
      if (script) {
        await navigator.clipboard.writeText(script)
        toast.success(t('Cloudflare Worker script copied to clipboard'))
      } else {
        toast.error(t('Failed to fetch script'))
      }
    } catch {
      toast.error(t('Failed to fetch script'))
    }
  }

  const handleDeployWorker = async () => {
    if (!cfAccountId.trim() || !cfApiToken.trim()) {
      toast.error(t('Account ID and API Token are required'))
      return
    }
    setCfDeploying(true)
    try {
      const res = await api.post('/api/proxy-pool/deploy-cloudflare-worker', {
        account_id: cfAccountId.trim(),
        api_token: cfApiToken.trim(),
        worker_name: cfWorkerName.trim() || 'better-api-proxy',
        name: form.name.trim() || 'Cloudflare Worker Proxy',
        enabled: form.enabled,
      })
      if (res.data?.success) {
        toast.success(
          t('Cloudflare Worker deployed and added as proxy successfully')
        )
        setDialogOpen(false)
        invalidateAll()
      } else {
        toast.error(res.data?.message || t('Deployment failed'))
      }
    } catch (err: unknown) {
      toast.error(err instanceof Error ? err.message : t('Deployment failed'))
    } finally {
      setCfDeploying(false)
    }
  }

  // Shared line parser for the paste area and the file picker.
  const parseBulkLines = (text: string) =>
    text
      .split('\n')
      .map((l) => l.trim())
      .filter((l) => l.length > 0 && !l.startsWith('#'))

  const handleBulkSave = async () => {
    const lines = bulkFileLines ?? parseBulkLines(bulkText)
    if (lines.length === 0) {
      toast.error(t('Please enter at least one proxy'))
      return
    }
    setIsBulkSaving(true)
    setBulkProgress({ done: 0, total: lines.length })
    // Chunked import: the browser never holds one giant request and the
    // server commits small, fast transactions instead of one all-or-nothing
    // import that can run for minutes without feedback.
    const CHUNK = 100
    let imported = 0
    try {
      for (let start = 0; start < lines.length; start += CHUNK) {
        const slice = lines.slice(start, start + CHUNK)
        const proxies = slice.map((url, idx) => ({
          url,
          name:
            lines.length === 1
              ? bulkBaseName.trim() || 'Proxy'
              : `${bulkBaseName.trim() || 'Proxy'}-${start + idx + 1}`,
          enabled: bulkEnabled,
        }))
        const res = await batchCreateProxies({
          base_name: bulkBaseName.trim() || 'Proxy',
          enabled: bulkEnabled,
          proxies,
        })
        if (!res.success) {
          toast.error(res.message || t('Failed to import proxies'))
          return
        }
        imported += res.data.count
        setBulkProgress({ done: start + slice.length, total: lines.length })
      }
      toast.success(
        t('Successfully imported {{count}} proxies', { count: imported })
      )
      setDialogOpen(false)
      setBulkText('')
      setBulkFileLines(null)
      setBulkFileName(null)
      invalidateAll()
    } catch (err: unknown) {
      toast.error(
        err instanceof Error ? err.message : t('Failed to import proxies')
      )
    } finally {
      setIsBulkSaving(false)
      setBulkProgress(null)
    }
  }

  const handleToggleProxyEnabled = async (proxy: ProxyPoolProxy) => {
    setTogglingProxyId(proxy.id)
    try {
      const res = await updateProxy(proxy.id, { enabled: !proxy.enabled })
      if (!res.success) {
        toast.error(res.message || t('Proxy could not be updated'))
        return
      }
      toast.success(!proxy.enabled ? t('Proxy enabled') : t('Proxy disabled'))
      invalidateAll()
    } catch (err: unknown) {
      toast.error(
        err instanceof Error ? err.message : t('Proxy could not be updated')
      )
    } finally {
      setTogglingProxyId(null)
    }
  }

  const detailQuery = useQuery({
    queryKey: ['proxy-pool-detail', detailTarget?.id],
    queryFn: async () => {
      if (!detailTarget) return null
      const res = await getProxyDetail(detailTarget.id)
      if (!res.success) {
        throw new Error(res.message || 'failed to load detail')
      }
      return res.data
    },
    enabled: !!detailTarget,
  })

  const proxiesQuery = useQuery({
    queryKey: ['proxy-pool-proxies', currentPage],
    queryFn: async () => {
      const res = await listProxies({
        page: currentPage,
        page_size: pageSize,
      })
      if (!res.success) {
        throw new Error(res.message || 'failed to load proxies')
      }
      if (Array.isArray(res.data)) {
        return {
          items: res.data,
          total: res.data.length,
          page: 1,
          page_size: res.data.length,
          total_pages: 1,
          enabled_count: res.data.filter((p) => p.enabled).length,
        }
      }
      return res.data
    },
  })

  const proxyList = proxiesQuery.data?.items ?? []
  const totalProxies = proxiesQuery.data?.total ?? 0
  const totalPages = proxiesQuery.data?.total_pages ?? 1
  const enabledCount =
    proxiesQuery.data?.enabled_count ??
    proxyList.filter((p) => p.enabled).length

  const [detailChannelId, setDetailChannelId] = useState<number | null>(null)
  const [assignmentsPage, setAssignmentsPage] = useState(1)
  const [publicPage, setPublicPage] = useState(1)

  const channelsQuery = useQuery({
    queryKey: ['proxy-pool-channels'],
    queryFn: async () => {
      const res = await listChannels()
      if (!res.success) {
        throw new Error(res.message || 'failed to load channels')
      }
      return Array.isArray(res.data) ? res.data : []
    },
    refetchInterval: (query) => {
      const channels = query.state.data ?? []
      const enabledTunnelChannels = channels.filter(
        (channel) => channel.psiphon_enabled && channel.status === 1
      )
      if (enabledTunnelChannels.length === 0) return false
      const needsAttention = enabledTunnelChannels.some((channel) => {
        const target = channel.vpngate_target_slots ?? 24
        const active = channel.vpngate_active_slots ?? 0
        const psiphonConnected =
          connectedPsiphonTunnels(
            channel.psiphon_status,
            channel.psiphon_tunnel_count
          ) > 0
        return !psiphonConnected && active < target
      })
      return needsAttention ? 5_000 : 15_000
    },
  })

  const channelDetailQuery = useQuery({
    queryKey: ['proxy-pool-channel-detail', detailChannelId, assignmentsPage],
    queryFn: async () => {
      if (detailChannelId === null) return null
      const res = await getChannelDetail(
        detailChannelId,
        assignmentsPage,
        20,
        1,
        false
      )
      if (!res.success) {
        throw new Error(res.message || 'failed to load channel detail')
      }
      return res.data
    },
    enabled: detailChannelId !== null,
    staleTime: 4_000,
    refetchInterval: (query) => {
      const data = query.state.data
      if (!data?.psiphon?.enabled && !data?.warp?.enabled) return false
      if (data.psiphon?.status === 'channel_disabled') return false
      const activeSlots = data.vpngate?.active_slots ?? 0
      const targetSlots = data.vpngate?.target_slots ?? 0
      const warmingSlots = data.vpngate?.warming_slots ?? 0
      const brokenSlot = (data.vpngate?.slots ?? []).some(
        (slot) => slot.status === 'error' || slot.status === 'degraded'
      )
      const warpStarting =
        data.warp?.status === 'starting' || data.warp?.status === 'rotating'
      if (
        warpStarting ||
        activeSlots === 0 ||
        warmingSlots > 0 ||
        brokenSlot ||
        (targetSlots > 0 && activeSlots < targetSlots)
      ) {
        return 5_000
      }
      return data.psiphon?.status === 'connected' ? 15_000 : 8_000
    },
    placeholderData: (previous) =>
      previous?.channel.id === detailChannelId ? previous : undefined,
  })

  const publicListsQuery = useQuery({
    queryKey: ['proxy-pool-public-lists', publicPage],
    queryFn: async () => {
      const res = await getPublicProxyLists(publicPage, 20)
      if (!res.success) {
        throw new Error(res.message || 'failed to load public proxy lists')
      }
      return res.data
    },
    // Proxy lists are a first-class pool type: load them as soon as the popup
    // opens instead of waiting for a channel detail selection.
    enabled: true,
    staleTime: 30_000,
    refetchInterval: 30_000,
    placeholderData: (previous) => previous,
  })
  const channelDetailData = channelDetailQuery.data
  const assignmentsPageCount = channelDetailData
    ? Math.max(
        1,
        Math.ceil(
          (channelDetailData.assignments_total || 0) /
            Math.max(1, channelDetailData.assignments_page_size || 20)
        )
      )
    : 1
  let psiphonBadgeClass = 'text-amber-600'
  let psiphonStatusLabel = t('Connecting...')
  const psiphonCount = connectedPsiphonTunnels(
    channelDetailData?.psiphon?.status,
    channelDetailData?.psiphon?.tunnel_count
  )
  if (psiphonCount > 0) {
    psiphonBadgeClass = 'border-emerald-500/40 text-emerald-600'
    psiphonStatusLabel = t('Connected')
  } else if (channelDetailData?.psiphon?.status === 'channel_disabled') {
    psiphonBadgeClass = 'text-muted-foreground'
    psiphonStatusLabel = t('Channel disabled')
  } else if (channelDetailData?.psiphon?.status === 'vpngate_only') {
    psiphonBadgeClass = 'text-muted-foreground'
    psiphonStatusLabel = t('Standby')
  } else if (channelDetailData?.psiphon?.status === 'reconnecting') {
    psiphonBadgeClass = 'text-amber-600'
    psiphonStatusLabel = t('Reconnecting...')
  } else if (channelDetailData?.psiphon?.status === 'error') {
    psiphonBadgeClass = 'border-destructive/40 text-destructive'
    psiphonStatusLabel = t('Unavailable')
  } else if (channelDetailData?.psiphon?.status === 'connected') {
    psiphonStatusLabel = t('Reconnecting...')
  }
  let warpBadgeClass = 'text-amber-600'
  let warpStatusLabel = t('Connecting...')
  if (channelDetailData?.warp?.status === 'connected') {
    warpBadgeClass = 'border-emerald-500/40 text-emerald-600'
    warpStatusLabel = t('Connected')
  } else if (channelDetailData?.warp?.status === 'error') {
    warpBadgeClass = 'border-destructive/40 text-destructive'
    warpStatusLabel = t('Unavailable')
  } else if (channelDetailData?.warp?.status === 'rotating') {
    warpStatusLabel = t('Rotating...')
  }

  const invalidateAll = () => {
    queryClient.invalidateQueries({ queryKey: ['proxy-pool-proxies'] })
    queryClient.invalidateQueries({ queryKey: ['proxy-pool-channels'] })
    queryClient.invalidateQueries({ queryKey: ['proxy-pool-public-lists'] })
  }

  const saveMutation = useMutation({
    mutationFn: async (state: ProxyFormState) => {
      if (state.id !== undefined) {
        return updateProxy(state.id, {
          name: state.name,
          url: state.url,
          enabled: state.enabled,
        })
      }
      return createProxy({
        name: state.name,
        url: state.url,
        enabled: state.enabled,
      })
    },
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Proxy could not be saved'))
        return
      }
      toast.success(
        form.id !== undefined ? t('Proxy updated') : t('Proxy added')
      )
      setDialogOpen(false)
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Proxy could not be saved'))
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => deleteProxy(id),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Proxy could not be deleted'))
        return
      }
      toast.success(t('Proxy deleted'))
      setDeleteTarget(null)
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Proxy could not be deleted'))
    },
  })

  const assignMutation = useMutation({
    mutationFn: (channelId: number) => assignProxiesEvenly(channelId),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(
          res.message === 'proxy_not_ready'
            ? t(
                'A recent successful check and free capacity are required. Test the proxy or wait for the automatic health check.'
              )
            : t('Proxies could not be assigned')
        )
        return
      }
      const data = res.data
      toast.success(
        t(
          '{{assigned}} key(s) bound to {{proxies}} proxies ({{perProxy}} keys per proxy)',
          {
            assigned: data.assigned,
            proxies: data.proxy_count,
            perProxy: data.per_proxy,
          }
        )
      )
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Proxies could not be assigned'))
    },
  })

  const deleteAllMutation = useMutation({
    mutationFn: () => deleteAllProxies(),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Proxies could not be deleted'))
        return
      }
      toast.success(
        t('Deleted all {{count}} proxies', { count: res.data.deleted })
      )
      setDeleteAllOpen(false)
      setSelectedProxyIds([])
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Proxies could not be deleted'))
    },
  })

  const manualAssignMutation = useMutation({
    mutationFn: ({
      channelId,
      proxyIds,
    }: {
      channelId: number
      proxyIds: number[]
    }) => assignProxiesManual(channelId, proxyIds),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(
          res.message === 'proxy_not_ready'
            ? t(
                'A recent successful check and free capacity are required. Test the proxy or wait for the automatic health check.'
              )
            : t('Proxies could not be assigned')
        )
        return
      }
      toast.success(
        t('{{assigned}} key(s) bound to {{proxies}} proxies', {
          assigned: res.data.assigned,
          proxies: res.data.proxy_count,
        })
      )
      setManualAssignTarget(null)
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Proxies could not be assigned'))
    },
  })

  const clearMutation = useMutation({
    mutationFn: (channelId: number) => clearAssignments(channelId),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Assignments could not be cleared'))
        return
      }
      toast.success(t('Assignments cleared'))
      setClearTarget(null)
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Assignments could not be cleared'))
    },
  })

  const psiphonAssignMutation = useMutation({
    mutationFn: (channelId: number) => assignChannelPsiphon(channelId),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Failed to enable VPNGate + Psiphon'))
        return
      }
      toast.success(t('VPNGate + Psiphon enabled for channel'))
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to enable VPNGate + Psiphon'))
    },
  })

  const psiphonRotateMutation = useMutation({
    mutationFn: (channelId: number) => rotateChannelPsiphon(channelId),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Failed to rotate VPNGate + Psiphon IP'))
        return
      }
      toast.success(
        res.data?.psiphon?.egress_ip
          ? t('VPNGate + Psiphon IP rotated: {{ip}}', {
              ip: res.data.psiphon.egress_ip,
            })
          : t('VPNGate + Psiphon IP rotated')
      )
      invalidateAll()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to rotate VPNGate + Psiphon IP'))
    },
  })

  const clearEventsMutation = useMutation({
    mutationFn: (vars: { channelId: number; all?: boolean }) =>
      vars.all
        ? clearAllProxyEvents()
        : clearChannelProxyEvents(vars.channelId),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Event log could not be cleared'))
        return
      }
      toast.success(t('Event log cleared'))
      void channelDetailQuery.refetch()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Event log could not be cleared'))
    },
  })

  const unassignMutation = useMutation({
    mutationFn: (id: number) => unassignProxy(id),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(res.message || t('Failed to remove proxy assignment'))
        return
      }
      toast.success(t('Proxy assignment removed'))
      queryClient.invalidateQueries({ queryKey: ['proxy-pool-detail'] })
      invalidateAll()
    },
    onError: (err: Error) => {
      toast.error(err.message || t('Failed to remove proxy assignment'))
    },
  })

  const rebalanceMutation = useMutation({
    mutationFn: () => rebalanceAllChannels(),
    onSuccess: (res) => {
      if (!res.success) {
        toast.error(
          res.message === 'proxy_not_ready'
            ? t(
                'A recent successful check and free capacity are required. Test the proxy or wait for the automatic health check.'
              )
            : t('Rebalance failed')
        )
        return
      }
      const data = res.data
      toast.success(
        t(
          'Balanced {{keys}} keys across {{proxies}} proxies for {{channels}} channels',
          {
            channels: data.rebalanced_channels,
            keys: data.total_keys_assigned,
            proxies: data.proxy_count,
          }
        )
      )
      invalidateAll()
    },
    onError: (err: Error) => {
      toast.error(err.message || t('Rebalance failed'))
    },
  })

  const handleTest = async (id: number) => {
    setTestingId(id)
    try {
      const res = await testProxy(id)
      const data = res.data
      if (!res.success) {
        toast.error(res.message || t('Proxy could not be tested'))
        return
      }
      if (!data) {
        toast.error(t('Proxy could not be tested'))
        return
      }
      if (data.skipped) {
        showSkippedCheck(data.retry_after, data.error)
        return
      }
      if (data.rate_limited || data.status === 'rate_limited') {
        toast.error(data.error?.trim() || t('Rate limited (429)'))
      } else if (data.ok) {
        toast.success(
          t('Proxy reachable - egress IP {{ip}} ({{latency}} ms)', {
            ip: data.egress_ip ?? '?',
            latency: data.latency_ms ?? 0,
          })
        )
      } else {
        toast.error(data.error?.trim() || t('Test failed'))
      }
      invalidateAll()
    } catch (error) {
      toast.error(
        getLocalizedServerErrorMessage(error, t) ||
          t('Proxy could not be tested')
      )
    } finally {
      setTestingId(null)
    }
  }

  const openCreateDialog = () => {
    setForm(EMPTY_FORM)
    setDialogOpen(true)
  }

  const openEditDialog = (proxy: ProxyPoolProxy) => {
    setForm({
      id: proxy.id,
      name: proxy.name,
      url: proxy.url,
      enabled: proxy.enabled,
    })
    setDialogOpen(true)
  }

  const submitForm = () => {
    const url = form.url.trim()
    if (!url) {
      toast.error(t('Proxy URL is required'))
      return
    }
    saveMutation.mutate({ ...form, url })
  }

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          <span className='truncate'>{t('Proxy Pool')}</span>
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='mx-auto flex w-full max-w-6xl flex-col gap-6'>
            <Card>
              <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3'>
                <div>
                  <CardTitle>{t('Proxies')}</CardTitle>
                  <CardDescription className='mt-1.5'>
                    {t(
                      'A recent successful check and free capacity are required. Test the proxy or wait for the automatic health check.'
                    )}
                  </CardDescription>
                </div>
                <div className='flex shrink-0 flex-wrap items-center justify-end gap-2'>
                  <Button
                    onClick={() => setDeleteAllOpen(true)}
                    variant='destructive'
                    size='sm'
                    disabled={totalProxies === 0}
                    className='h-9'
                  >
                    <Trash2 className='mr-1.5 h-4 w-4' />
                    {t('Delete all')}
                  </Button>
                  <Button onClick={openCreateDialog} className='h-9'>
                    <Plus className='mr-2 h-4 w-4' />
                    {t('Add proxy')}
                  </Button>
                </div>
              </CardHeader>
              <CardContent>
                {(() => {
                  if (proxiesQuery.isLoading) {
                    return (
                      <div className='text-muted-foreground flex h-24 items-center justify-center text-sm'>
                        <Loader2 className='mr-2 h-4 w-4 animate-spin' />
                        {t('Loading')}
                      </div>
                    )
                  }
                  if (proxiesQuery.isError) {
                    return (
                      <div className='border-destructive/40 bg-destructive/5 rounded-lg border p-4 text-sm'>
                        {t('Proxies could not be loaded')}
                      </div>
                    )
                  }
                  if (totalProxies === 0) {
                    return (
                      <div className='flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed p-8 text-center'>
                        <Waypoints className='text-muted-foreground h-8 w-8' />
                        <p className='text-sm font-medium'>
                          {t('No proxies in the pool yet')}
                        </p>
                        <p className='text-muted-foreground text-xs'>
                          {t(
                            'Add your first proxy to start routing keys through it.'
                          )}
                        </p>
                      </div>
                    )
                  }
                  return (
                    <>
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead className='w-[40px]'>
                              <Checkbox
                                checked={
                                  proxyList.length > 0 &&
                                  selectedProxyIds.length === proxyList.length
                                }
                                onCheckedChange={(checked) => {
                                  if (checked) {
                                    setSelectedProxyIds(
                                      proxyList.map((p) => p.id)
                                    )
                                  } else {
                                    setSelectedProxyIds([])
                                  }
                                }}
                                aria-label={t('Select all')}
                              />
                            </TableHead>
                            <TableHead>{t('Name')}</TableHead>
                            <TableHead>{t('URL')}</TableHead>
                            <TableHead>{t('Type')}</TableHead>
                            <TableHead>{t('Status')}</TableHead>
                            <TableHead>{t('Last test')}</TableHead>
                            <TableHead className='w-[160px] text-right'>
                              {t('Actions')}
                            </TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {proxyList.map((proxy) => (
                            <TableRow
                              key={proxy.id}
                              className={cn(
                                !proxy.enabled && DISABLED_ROW_DESKTOP,
                                proxy.enabled &&
                                  selectedProxyIds.includes(proxy.id) &&
                                  'bg-muted/40'
                              )}
                            >
                              <TableCell>
                                <Checkbox
                                  checked={selectedProxyIds.includes(proxy.id)}
                                  onCheckedChange={(checked) => {
                                    setSelectedProxyIds((prev) =>
                                      checked
                                        ? [...prev, proxy.id]
                                        : prev.filter((id) => id !== proxy.id)
                                    )
                                  }}
                                  aria-label={`Select ${proxy.name}`}
                                />
                              </TableCell>
                              <TableCell className='font-medium'>
                                <div className='flex items-center gap-2'>
                                  <span>{proxy.name || t('Unnamed')}</span>
                                  {proxy.assigned_keys !== undefined &&
                                  proxy.assigned_keys > 0 ? (
                                    <Badge
                                      variant='outline'
                                      className='text-[11px] font-medium'
                                    >
                                      {proxy.assigned_keys} / {t('Assigned')}
                                    </Badge>
                                  ) : (
                                    <Badge
                                      variant='secondary'
                                      className='text-[11px] font-normal'
                                    >
                                      {t('Backup')}
                                    </Badge>
                                  )}
                                </div>
                              </TableCell>
                              <TableCell
                                className='max-w-[280px] truncate font-mono text-xs'
                                title={proxy.url}
                              >
                                {proxy.url}
                              </TableCell>
                              <TableCell>
                                <div className='flex items-center gap-1.5'>
                                  {getProxyProtocol(proxy) ? (
                                    <Badge
                                      variant='outline'
                                      className='px-1.5 py-0 font-mono text-[10px] uppercase'
                                    >
                                      {getProxyProtocol(proxy)}
                                    </Badge>
                                  ) : null}
                                  {proxy.country_code ? (
                                    <img
                                      src={`https://flagcdn.com/20x15/${proxy.country_code.toLowerCase()}.png`}
                                      alt={proxy.country_code}
                                      title={(() => {
                                        let t1 =
                                          proxy.country_name ||
                                          proxy.country_code
                                        if (proxy.city) t1 += ` - ${proxy.city}`
                                        if (proxy.isp) t1 += ` (${proxy.isp})`
                                        return t1
                                      })()}
                                      className='inline-block h-3.5 w-auto shrink-0 rounded-xs shadow-xs'
                                      onError={(e) => {
                                        ;(
                                          e.target as HTMLElement
                                        ).style.display = 'none'
                                      }}
                                    />
                                  ) : null}
                                </div>
                              </TableCell>
                              <TableCell>
                                {(() => {
                                  if (proxy.enabled) {
                                    return (
                                      <StatusBadge
                                        label={t('Enabled')}
                                        variant='success'
                                        size='sm'
                                        copyable={false}
                                      />
                                    )
                                  }
                                  if (proxy.auto_disabled) {
                                    return (
                                      <StatusBadge
                                        label={t('Auto-disabled')}
                                        variant='warning'
                                        size='sm'
                                        copyable={false}
                                      />
                                    )
                                  }
                                  return (
                                    <StatusBadge
                                      label={t('Disabled')}
                                      variant='danger'
                                      size='sm'
                                      copyable={false}
                                    />
                                  )
                                })()}
                              </TableCell>
                              <TableCell>
                                {(() => {
                                  if (proxy.last_tested_at === 0) {
                                    return (
                                      <span className='text-muted-foreground text-xs'>
                                        {t('Never')}
                                      </span>
                                    )
                                  }
                                  if (proxy.last_test_status === 'ok') {
                                    return (
                                      <span
                                        className='text-xs text-emerald-600'
                                        title={
                                          proxy.last_test_error ||
                                          formatTimestampRelative(
                                            proxy.last_tested_at
                                          )
                                        }
                                      >
                                        {t('OK')} ·{' '}
                                        {formatTimestampRelative(
                                          proxy.last_tested_at
                                        )}
                                      </span>
                                    )
                                  }
                                  if (
                                    proxy.last_test_status === 'rate_limited'
                                  ) {
                                    return (
                                      <span
                                        className='text-xs text-amber-600 dark:text-amber-400'
                                        title={
                                          proxy.last_test_error ||
                                          t('Rate limited (429)')
                                        }
                                      >
                                        {t('Rate limited (429)')} ·{' '}
                                        {formatTimestampRelative(
                                          proxy.last_tested_at
                                        )}
                                      </span>
                                    )
                                  }
                                  return (
                                    <span
                                      className='text-destructive text-xs'
                                      title={
                                        proxy.last_test_error ||
                                        t('Test failed')
                                      }
                                    >
                                      {t('Fail')} ·{' '}
                                      {formatTimestampRelative(
                                        proxy.last_tested_at
                                      )}
                                    </span>
                                  )
                                })()}
                              </TableCell>
                              <TableCell>
                                <div className='flex justify-end gap-1'>
                                  <TooltipProvider>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            disabled={
                                              togglingProxyId === proxy.id
                                            }
                                            onClick={() =>
                                              void handleToggleProxyEnabled(
                                                proxy
                                              )
                                            }
                                            aria-label={
                                              proxy.enabled
                                                ? t('Disable')
                                                : t('Enable')
                                            }
                                            className={
                                              proxy.enabled
                                                ? 'text-destructive hover:text-destructive'
                                                : 'text-emerald-600 hover:text-emerald-600'
                                            }
                                          >
                                            {(() => {
                                              if (
                                                togglingProxyId === proxy.id
                                              ) {
                                                return (
                                                  <Loader2 className='h-4 w-4 animate-spin' />
                                                )
                                              }
                                              if (proxy.enabled) {
                                                return (
                                                  <PowerOff className='h-4 w-4' />
                                                )
                                              }
                                              return (
                                                <Power className='h-4 w-4' />
                                              )
                                            })()}
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {proxy.enabled
                                          ? t('Disable')
                                          : t('Enable')}
                                      </TooltipContent>
                                    </Tooltip>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            onClick={() =>
                                              openEditDialog(proxy)
                                            }
                                            aria-label={t('Edit proxy')}
                                          >
                                            <Pencil className='h-4 w-4' />
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Edit')}
                                      </TooltipContent>
                                    </Tooltip>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            disabled={
                                              testingId !== null ||
                                              isBatchTesting
                                            }
                                            onClick={() =>
                                              void handleTest(proxy.id)
                                            }
                                            aria-label={t('Test proxy')}
                                          >
                                            {testingId === proxy.id ? (
                                              <Loader2 className='h-4 w-4 animate-spin' />
                                            ) : (
                                              <Gauge className='h-4 w-4' />
                                            )}
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Latency check')}
                                      </TooltipContent>
                                    </Tooltip>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            onClick={() =>
                                              setDetailTarget(proxy)
                                            }
                                            aria-label={t('Proxy details')}
                                          >
                                            <Eye className='h-4 w-4' />
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Proxy details & usage')}
                                      </TooltipContent>
                                    </Tooltip>
                                    <Tooltip>
                                      <TooltipTrigger
                                        render={
                                          <Button
                                            size='icon'
                                            variant='ghost'
                                            onClick={() =>
                                              setDeleteTarget(proxy)
                                            }
                                            aria-label={t('Delete proxy')}
                                          >
                                            <Trash2 className='h-4 w-4' />
                                          </Button>
                                        }
                                      />
                                      <TooltipContent>
                                        {t('Delete')}
                                      </TooltipContent>
                                    </Tooltip>
                                  </TooltipProvider>
                                </div>
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                      {totalPages > 1 && (
                        <div className='flex flex-wrap items-center justify-between gap-3 border-t px-2 pt-4'>
                          <div className='text-muted-foreground text-xs'>
                            {t(
                              'Showing page {{page}} of {{totalPages}} ({{total}} total proxies)',
                              {
                                page: currentPage,
                                totalPages,
                                total: totalProxies,
                              }
                            )}
                          </div>
                          <div className='flex items-center gap-2'>
                            <Button
                              variant='outline'
                              size='sm'
                              disabled={
                                currentPage <= 1 || proxiesQuery.isLoading
                              }
                              onClick={() =>
                                setCurrentPage((p) => Math.max(1, p - 1))
                              }
                              className='h-8 text-xs'
                            >
                              {t('Previous')}
                            </Button>
                            <span className='px-2 text-xs font-medium'>
                              {currentPage} / {totalPages}
                            </span>
                            <Button
                              variant='outline'
                              size='sm'
                              disabled={
                                currentPage >= totalPages ||
                                proxiesQuery.isLoading
                              }
                              onClick={() =>
                                setCurrentPage((p) =>
                                  Math.min(totalPages, p + 1)
                                )
                              }
                              className='h-8 text-xs'
                            >
                              {t('Next')}
                            </Button>
                          </div>
                        </div>
                      )}
                    </>
                  )
                })()}
              </CardContent>
            </Card>

            {([true, false] as const).map((anonymous) => {
              const channels = (channelsQuery.data ?? []).filter(
                (channel) => [65, 68, 69].includes(channel.type) === anonymous
              )
              return (
                <Card key={String(anonymous)}>
                  <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3'>
                    <div>
                      <CardTitle>
                        {anonymous
                          ? t('Anonymous channel assignments')
                          : t('Multi-key channel assignments')}
                      </CardTitle>
                      <CardDescription className='mt-1.5'>
                        {anonymous
                          ? t(
                              'Anonymous channels can use managed tunnels and proxy pools.'
                            )
                          : t(
                              'Multi-key channels use only manually added proxies. Public proxy lists and managed tunnels are excluded.'
                            )}
                      </CardDescription>
                    </div>
                    <Button
                      variant='outline'
                      size='sm'
                      disabled={
                        rebalanceMutation.isPending || enabledCount === 0
                      }
                      onClick={() => rebalanceMutation.mutate()}
                      className='shrink-0'
                    >
                      {rebalanceMutation.isPending ? (
                        <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                      ) : (
                        <RefreshCw className='mr-1.5 h-3.5 w-3.5' />
                      )}
                      {t('Rebalance All')}
                    </Button>
                  </CardHeader>
                  <CardContent>
                    {(() => {
                      if (channelsQuery.isLoading) {
                        return (
                          <div className='text-muted-foreground flex h-24 items-center justify-center text-sm'>
                            <Loader2 className='mr-2 h-4 w-4 animate-spin' />
                            {t('Loading')}
                          </div>
                        )
                      }
                      if (channelsQuery.isError) {
                        return (
                          <div className='border-destructive/40 bg-destructive/5 rounded-lg border p-4 text-sm'>
                            {t('Channels could not be loaded')}
                          </div>
                        )
                      }
                      if (channels.length === 0) {
                        return (
                          <p className='text-muted-foreground text-sm'>
                            {t(
                              'No eligible channels found. Create one from the Channels page first.'
                            )}
                          </p>
                        )
                      }
                      return (
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>{t('Channel')}</TableHead>
                              <TableHead>{t('Keys')}</TableHead>
                              <TableHead>{t('Assigned')}</TableHead>
                              <TableHead className='w-[180px] text-right'>
                                {t('Actions')}
                              </TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {channels.map((channel) => {
                              const isAnon =
                                channel.type === 65 ||
                                channel.type === 68 ||
                                channel.type === 69
                              const isPsiphon =
                                isAnon && Boolean(channel.psiphon_enabled)
                              const channelDisabled = channel.status !== 1
                              const hasProxies = channel.assigned_keys > 0
                              const liveDetail =
                                channelDetailData?.channel.id === channel.id
                                  ? channelDetailData
                                  : null
                              const vgActive =
                                liveDetail?.vpngate?.active_slots ??
                                channel.vpngate_active_slots ??
                                0
                              const vgTargetRaw =
                                liveDetail?.vpngate?.target_slots ??
                                channel.vpngate_target_slots
                              const vgTarget =
                                typeof vgTargetRaw === 'number' &&
                                vgTargetRaw > 0
                                  ? vgTargetRaw
                                  : 24
                              const psiphonTargetRaw =
                                liveDetail?.psiphon?.target_tunnels ??
                                channel.psiphon_target_tunnels
                              const psiphonTarget =
                                typeof psiphonTargetRaw === 'number' &&
                                psiphonTargetRaw > 0
                                  ? psiphonTargetRaw
                                  : 24
                              const psiphonStatus =
                                liveDetail?.psiphon?.status ??
                                channel.psiphon_status
                              const psiphonError =
                                liveDetail?.psiphon?.last_error ||
                                channel.psiphon_error ||
                                ''
                              const psiphonEgressIP =
                                liveDetail?.psiphon?.egress_ip ||
                                channel.psiphon_egress_ip ||
                                ''
                              let psCount = connectedPsiphonTunnels(
                                channel.psiphon_status,
                                channel.psiphon_tunnel_count
                              )
                              if (liveDetail) {
                                psCount = connectedPsiphonTunnels(
                                  liveDetail.psiphon?.status,
                                  liveDetail.psiphon?.tunnel_count
                                )
                              }
                              const warpActive =
                                (liveDetail?.warp?.status ??
                                  channel.warp_status) === 'connected'
                                  ? 1
                                  : 0
                              const proxyListTotal =
                                publicListsQuery.data?.total ??
                                channel.proxy_list_total ??
                                0
                              const assignedSummary = [
                                `Psiphon ${psCount}/${psiphonTarget}`,
                                `VPNGate ${vgActive}/${vgTarget}`,
                                `WARP ${warpActive}/1`,
                                `${t('Proxy Lists')} ${proxyListTotal}`,
                              ].join(' · ')
                              let isComplete =
                                channel.assigned_keys === channel.multi_key_size
                              if (channelDisabled) {
                                isComplete = false
                              } else if (isPsiphon) {
                                isComplete =
                                  psiphonStatus === 'connected' || vgActive > 0
                              } else if (isAnon) {
                                isComplete = hasProxies
                              }
                              const canRevert = hasProxies || isPsiphon
                              let statusNode: ReactNode
                              if (channelDisabled) {
                                statusNode = (
                                  <Badge variant='secondary'>
                                    {t('Channel disabled')}
                                  </Badge>
                                )
                              } else if (isPsiphon) {
                                const psConnected = psCount > 0
                                const psError = psiphonStatus === 'error'
                                const hasAnyHealthy =
                                  vgActive > 0 || psConnected
                                let psShortLabel = t('Connecting...')
                                if (psConnected && psiphonEgressIP) {
                                  psShortLabel = psiphonEgressIP
                                } else if (psConnected) {
                                  psShortLabel = t('Connected')
                                } else if (psiphonStatus === 'vpngate_only') {
                                  psShortLabel = t('Standby')
                                } else if (psiphonStatus === 'reconnecting') {
                                  psShortLabel = t('Reconnecting...')
                                } else if (psError) {
                                  psShortLabel = t('Unavailable')
                                }
                                let psBadgeClass =
                                  'border-amber-500/40 text-amber-600 dark:text-amber-400'
                                if (hasAnyHealthy) {
                                  psBadgeClass =
                                    'border-emerald-500/40 bg-emerald-500/5 text-emerald-600 dark:text-emerald-400'
                                } else if (psError) {
                                  psBadgeClass =
                                    'border-destructive/40 text-destructive'
                                }
                                statusNode = (
                                  <Badge
                                    variant='outline'
                                    className={cn(psBadgeClass)}
                                    title={
                                      psiphonError ||
                                      `${assignedSummary} · ${psShortLabel}`
                                    }
                                  >
                                    {assignedSummary}
                                  </Badge>
                                )
                              } else {
                                statusNode = (
                                  <Badge
                                    variant={
                                      channel.assigned_keys === 0
                                        ? 'secondary'
                                        : 'outline'
                                    }
                                    className={cn(
                                      isComplete
                                        ? 'text-emerald-600'
                                        : undefined
                                    )}
                                  >
                                    {channel.assigned_keys} /{' '}
                                    {isAnon ? '∞' : channel.multi_key_size}
                                  </Badge>
                                )
                              }
                              return (
                                <TableRow
                                  key={channel.id}
                                  className={cn(
                                    channelDisabled && 'opacity-60'
                                  )}
                                >
                                  <TableCell>
                                    <div className='font-medium'>
                                      {channel.name}
                                    </div>
                                    <div className='text-muted-foreground text-xs'>
                                      #{channel.id}
                                    </div>
                                  </TableCell>
                                  <TableCell>
                                    {isAnon ? '∞' : channel.multi_key_size}
                                  </TableCell>
                                  <TableCell>{statusNode}</TableCell>
                                  <TableCell>
                                    <div className='flex justify-end gap-1'>
                                      <TooltipProvider>
                                        <Tooltip>
                                          <TooltipTrigger
                                            render={
                                              <Button
                                                size='icon'
                                                variant='ghost'
                                                onClick={() => {
                                                  setAssignmentsPage(1)
                                                  setDetailChannelId(channel.id)
                                                }}
                                                aria-label={t('Channel detail')}
                                              >
                                                <Info className='h-4 w-4' />
                                              </Button>
                                            }
                                          />
                                          <TooltipContent>
                                            {t('Channel detail')}
                                          </TooltipContent>
                                        </Tooltip>

                                        {/* Anonymous channels (OpenCode, Kilo Code, OHVCloud): Unified VPNGate + Psiphon button */}
                                        {isAnon &&
                                          !isPsiphon &&
                                          !hasProxies &&
                                          !channelDisabled && (
                                            <Tooltip>
                                              <TooltipTrigger
                                                render={
                                                  <Button
                                                    size='icon'
                                                    variant='ghost'
                                                    disabled={
                                                      psiphonAssignMutation.isPending &&
                                                      psiphonAssignMutation.variables ===
                                                        channel.id
                                                    }
                                                    onClick={() =>
                                                      psiphonAssignMutation.mutate(
                                                        channel.id
                                                      )
                                                    }
                                                    aria-label={t(
                                                      'Enable VPNGate + Psiphon'
                                                    )}
                                                  >
                                                    {psiphonAssignMutation.isPending &&
                                                    psiphonAssignMutation.variables ===
                                                      channel.id ? (
                                                      <Loader2 className='h-4 w-4 animate-spin' />
                                                    ) : (
                                                      <Shield className='h-4 w-4' />
                                                    )}
                                                  </Button>
                                                }
                                              />
                                              <TooltipContent className='max-w-xs'>
                                                <div>
                                                  {t(
                                                    'Enable VPNGate + Psiphon (Multi-Tunnel Pool + Failover)'
                                                  )}
                                                </div>
                                                <div className='mt-1 text-[11px] opacity-80'>
                                                  {assignedSummary}
                                                </div>
                                              </TooltipContent>
                                            </Tooltip>
                                          )}

                                        {/* Unified VPNGate + Psiphon active: Rotate IP button (Manual & Evenly hidden) */}
                                        {isPsiphon && !channelDisabled && (
                                          <Tooltip>
                                            <TooltipTrigger
                                              render={
                                                <Button
                                                  size='icon'
                                                  variant='ghost'
                                                  disabled={
                                                    psiphonRotateMutation.isPending &&
                                                    psiphonRotateMutation.variables ===
                                                      channel.id
                                                  }
                                                  onClick={() =>
                                                    psiphonRotateMutation.mutate(
                                                      channel.id
                                                    )
                                                  }
                                                  aria-label={t(
                                                    'Rotate VPNGate + Psiphon IP'
                                                  )}
                                                >
                                                  {psiphonRotateMutation.isPending &&
                                                  psiphonRotateMutation.variables ===
                                                    channel.id ? (
                                                    <Loader2 className='h-4 w-4 animate-spin' />
                                                  ) : (
                                                    <RefreshCw className='h-4 w-4' />
                                                  )}
                                                </Button>
                                              }
                                            />
                                            <TooltipContent>
                                              {t('Rotate VPNGate + Psiphon IP')}
                                            </TooltipContent>
                                          </Tooltip>
                                        )}

                                        {/* Manual & Evenly assign hidden when Psiphon is bound or the channel is disabled */}
                                        {!isPsiphon && !channelDisabled && (
                                          <>
                                            <Tooltip>
                                              <TooltipTrigger
                                                render={
                                                  <Button
                                                    size='icon'
                                                    variant='ghost'
                                                    disabled={
                                                      manualAssignMutation.isPending
                                                    }
                                                    onClick={() => {
                                                      setManualAssignTarget(
                                                        channel.id
                                                      )
                                                    }}
                                                    aria-label={t(
                                                      'Assign manually'
                                                    )}
                                                  >
                                                    <ListChecks className='h-4 w-4' />
                                                  </Button>
                                                }
                                              />
                                              <TooltipContent>
                                                {t('Assign manually')}
                                              </TooltipContent>
                                            </Tooltip>
                                            <Tooltip>
                                              <TooltipTrigger
                                                render={
                                                  <Button
                                                    size='icon'
                                                    variant='ghost'
                                                    disabled={
                                                      (assignMutation.isPending &&
                                                        assignMutation.variables ===
                                                          channel.id) ||
                                                      enabledCount === 0
                                                    }
                                                    onClick={() =>
                                                      assignMutation.mutate(
                                                        channel.id
                                                      )
                                                    }
                                                    aria-label={t(
                                                      'Assign evenly'
                                                    )}
                                                  >
                                                    {assignMutation.isPending &&
                                                      assignMutation.variables ===
                                                        channel.id && (
                                                        <Loader2 className='h-4 w-4 animate-spin' />
                                                      )}
                                                    {(!assignMutation.isPending ||
                                                      assignMutation.variables !==
                                                        channel.id) &&
                                                      isComplete && (
                                                        <CheckCircle2 className='h-4 w-4 text-emerald-600' />
                                                      )}
                                                    {(!assignMutation.isPending ||
                                                      assignMutation.variables !==
                                                        channel.id) &&
                                                      !isComplete && (
                                                        <Waypoints className='h-4 w-4' />
                                                      )}
                                                  </Button>
                                                }
                                              />
                                              <TooltipContent>
                                                {t('Assign evenly')}
                                              </TooltipContent>
                                            </Tooltip>
                                          </>
                                        )}

                                        <Tooltip>
                                          <TooltipTrigger
                                            render={
                                              <Button
                                                size='icon'
                                                variant='ghost'
                                                disabled={
                                                  clearMutation.isPending ||
                                                  !canRevert
                                                }
                                                onClick={() =>
                                                  setClearTarget(channel)
                                                }
                                                aria-label={t(
                                                  'Revert Distribution'
                                                )}
                                              >
                                                <Undo2 className='h-4 w-4' />
                                              </Button>
                                            }
                                          />
                                          <TooltipContent>
                                            {t('Revert Distribution')}
                                          </TooltipContent>
                                        </Tooltip>
                                      </TooltipProvider>
                                    </div>
                                  </TableCell>
                                </TableRow>
                              )
                            })}
                          </TableBody>
                        </Table>
                      )
                    })()}
                  </CardContent>
                </Card>
              )
            })}
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='flex max-h-[90vh] w-[95vw] max-w-lg flex-col overflow-hidden p-0 sm:max-h-[85vh] sm:w-full'>
          <DialogHeader className='shrink-0 border-b p-5 pb-3 sm:p-6'>
            <DialogTitle>
              {form.id !== undefined ? t('Edit proxy') : t('Add proxy')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'Add an HTTP/HTTPS/SOCKS5/SOCKS5H proxy or a Cloudflare Worker proxy.'
              )}
            </DialogDescription>
          </DialogHeader>

          <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6'>
            {form.id === undefined && (
              <Tabs
                value={proxyTab}
                onValueChange={(v) =>
                  setProxyTab(v as 'line' | 'cloudflare' | 'bulk')
                }
                className='w-full'
              >
                <TabsList className='grid w-full grid-cols-3'>
                  <TabsTrigger value='line' className='text-xs'>
                    {t('Proxy URL')}
                  </TabsTrigger>
                  <TabsTrigger value='cloudflare' className='text-xs'>
                    {t('Cloudflare Worker')}
                  </TabsTrigger>
                  <TabsTrigger value='bulk' className='text-xs'>
                    {t('Bulk Import')}
                  </TabsTrigger>
                </TabsList>

                <TabsContent value='line' className='mt-3'>
                  <div className='flex flex-col gap-4 py-1'>
                    <div className='flex flex-col gap-2'>
                      <Label htmlFor='proxy-name'>{t('Name')}</Label>
                      <Input
                        id='proxy-name'
                        value={form.name}
                        onChange={(event) =>
                          setForm({ ...form, name: event.target.value })
                        }
                        placeholder={t('Residential DE 01')}
                        autoComplete='off'
                      />
                    </div>
                    <div className='flex flex-col gap-2'>
                      <Label htmlFor='proxy-url'>{t('URL')}</Label>
                      <Input
                        id='proxy-url'
                        value={form.url}
                        onChange={(event) =>
                          setForm({ ...form, url: event.target.value })
                        }
                        placeholder='http://user:password@host:port, [ipv6]:port, socks5:// or socks5h://...'
                        autoComplete='off'
                        spellCheck={false}
                      />
                    </div>
                    <div className='flex items-center justify-between rounded-lg border p-3'>
                      <div>
                        <Label
                          htmlFor='proxy-enabled'
                          className='cursor-pointer text-xs font-medium'
                        >
                          {t('Enabled')}
                        </Label>
                        <p className='text-muted-foreground text-[11px]'>
                          {t(
                            'Disabled proxies keep their URLs but receive no keys.'
                          )}
                        </p>
                      </div>
                      <Switch
                        id='proxy-enabled'
                        checked={form.enabled}
                        onCheckedChange={(checked) =>
                          setForm({ ...form, enabled: checked })
                        }
                      />
                    </div>
                  </div>
                </TabsContent>

                <TabsContent value='cloudflare' className='mt-3 space-y-4'>
                  <div className='flex items-start gap-2.5 rounded-xl border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400'>
                    <AlertTriangle className='mt-0.5 size-4 shrink-0' />
                    <p className='leading-relaxed'>
                      {t(
                        'Cloudflare worker proxies may have high latency and IP instability, not recommended for high performance requirements.'
                      )}
                    </p>
                  </div>

                  <div className='bg-muted/20 space-y-2 rounded-xl border p-3'>
                    <div className='flex items-center justify-between'>
                      <div className='text-xs font-semibold'>
                        {t('1. Worker Script')}
                      </div>
                      <Button
                        size='sm'
                        variant='outline'
                        type='button'
                        onClick={() => void copyWorkerScript()}
                      >
                        <Copy className='me-1.5 h-3.5 w-3.5' />
                        {t('Copy Script')}
                      </Button>
                    </div>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'You can create a new Worker in the Cloudflare dashboard and paste this script to deploy it.'
                      )}
                    </p>
                  </div>

                  <div className='space-y-3 rounded-xl border p-3'>
                    <div className='text-xs font-semibold'>
                      {t('2. One-Click Auto Deploy')}
                    </div>
                    <div className='space-y-2'>
                      <Label className='text-xs'>
                        {t('Cloudflare Account ID')}
                      </Label>
                      <Input
                        className='font-mono text-xs'
                        value={cfAccountId}
                        onChange={(e) => setCfAccountId(e.target.value)}
                        placeholder='e.g. 1a2b3c4d5e...'
                      />
                    </div>
                    <div className='space-y-2'>
                      <Label className='text-xs'>
                        {t('Cloudflare API Token')}
                      </Label>
                      <Input
                        className='font-mono text-xs'
                        type='password'
                        value={cfApiToken}
                        onChange={(e) => setCfApiToken(e.target.value)}
                        placeholder='Workers Edit token'
                      />
                    </div>
                    <div className='space-y-2'>
                      <Label className='text-xs'>{t('Worker Name')}</Label>
                      <Input
                        className='text-xs'
                        value={cfWorkerName}
                        onChange={(e) => setCfWorkerName(e.target.value)}
                        placeholder='better-api-proxy'
                      />
                    </div>
                    <Button
                      type='button'
                      className='w-full'
                      disabled={cfDeploying}
                      onClick={() => void handleDeployWorker()}
                    >
                      {cfDeploying ? (
                        <>
                          <Loader2 className='me-2 h-4 w-4 animate-spin' />
                          {t('Deploying...')}
                        </>
                      ) : (
                        <>
                          <Cloud className='me-2 h-4 w-4' />
                          {t('Deploy to Cloudflare Workers & Add')}
                        </>
                      )}
                    </Button>
                  </div>

                  <div className='space-y-2'>
                    <Label className='text-xs'>
                      {t('Or Enter Existing Worker URL')}
                    </Label>
                    <Input
                      className='font-mono text-xs'
                      value={form.url}
                      onChange={(e) =>
                        setForm({
                          ...form,
                          url: e.target.value,
                          name: form.name || 'Cloudflare Worker',
                        })
                      }
                      placeholder='https://my-proxy.workers.dev'
                    />
                  </div>

                  <div className='flex items-center justify-between rounded-lg border p-3'>
                    <div>
                      <Label
                        htmlFor='cf-proxy-enabled'
                        className='cursor-pointer text-xs font-medium'
                      >
                        {t('Enabled')}
                      </Label>
                      <p className='text-muted-foreground text-[11px]'>
                        {t(
                          'Disabled proxies keep their URLs but receive no keys.'
                        )}
                      </p>
                    </div>
                    <Switch
                      id='cf-proxy-enabled'
                      checked={form.enabled}
                      onCheckedChange={(checked) =>
                        setForm({ ...form, enabled: checked })
                      }
                    />
                  </div>
                </TabsContent>

                <TabsContent value='bulk' className='mt-3 space-y-4'>
                  <div className='space-y-2'>
                    <Label
                      htmlFor='bulk-base-name'
                      className='text-xs font-medium'
                    >
                      {t('Base Name')}
                    </Label>
                    <Input
                      id='bulk-base-name'
                      value={bulkBaseName}
                      onChange={(e) => setBulkBaseName(e.target.value)}
                      placeholder='Proxy (Proxy-1, Proxy-2...)'
                      autoComplete='off'
                    />
                  </div>

                  <div className='space-y-2'>
                    <div className='flex items-center justify-between'>
                      <Label
                        htmlFor='bulk-text'
                        className='text-xs font-medium'
                      >
                        {t('Proxies (One per line)')}
                      </Label>
                      <label className='text-primary flex cursor-pointer items-center gap-1 text-xs hover:underline'>
                        <Upload className='size-3.5' />
                        <span>{t('Upload .txt file')}</span>
                        <input
                          type='file'
                          accept='.txt,text/plain'
                          className='hidden'
                          onChange={(e) => {
                            const file = e.target.files?.[0]
                            if (file) {
                              const reader = new FileReader()
                              reader.addEventListener('load', () => {
                                if (typeof reader.result === 'string') {
                                  const parsed = parseBulkLines(reader.result)
                                  setBulkFileLines(parsed)
                                  setBulkFileName(file.name)
                                  setBulkText('')
                                }
                              })
                              reader.readAsText(file)
                            }
                            // allow picking the same file again after removing it
                            e.target.value = ''
                          }}
                        />
                      </label>
                    </div>
                    {bulkFileLines !== null ? (
                      <div className='border-border bg-muted/40 space-y-2 rounded-md border p-3'>
                        <div className='flex items-center gap-2'>
                          <FileText className='text-muted-foreground size-4 shrink-0' />
                          <div className='min-w-0 flex-1'>
                            <p className='truncate text-xs font-medium'>
                              {bulkFileName ?? t('Pasted text')}
                            </p>
                            <p className='text-muted-foreground text-[11px]'>
                              {t('{{count}} proxies ready to import', {
                                count: bulkFileLines.length,
                              })}
                            </p>
                          </div>
                          <button
                            type='button'
                            className='text-muted-foreground hover:bg-muted hover:text-foreground rounded p-1'
                            onClick={() => {
                              setBulkFileLines(null)
                              setBulkFileName(null)
                            }}
                            aria-label={t('Remove file')}
                          >
                            <X className='size-4' />
                          </button>
                        </div>
                        <pre className='bg-background/60 text-muted-foreground max-h-28 overflow-auto rounded p-2 font-mono text-[10px] leading-4'>
                          {bulkFileLines.slice(0, 6).join('\n')}
                          {bulkFileLines.length > 6
                            ? `\n… +${bulkFileLines.length - 6}`
                            : ''}
                        </pre>
                      </div>
                    ) : (
                      <Textarea
                        id='bulk-text'
                        value={bulkText}
                        onChange={(e) => {
                          const value = e.target.value
                          // Very large pastes would freeze a controlled textarea -
                          // parse them straight into the file-mode summary instead.
                          if (value.length > 100_000) {
                            const parsed = parseBulkLines(value)
                            setBulkFileLines(parsed)
                            setBulkFileName(null)
                            setBulkText('')
                            return
                          }
                          setBulkText(value)
                        }}
                        placeholder='socks5://1.2.3.4:1080, socks5h://user:pass@1.2.3.4:1080, socks4://user:pass@1.2.3.4:1080, 1.2.3.4:8080:user:pass, http://1.2.3.4:8080 (one per line)'
                        rows={5}
                        className='font-mono text-xs'
                      />
                    )}
                    <p className='text-muted-foreground text-[11px]'>
                      {t(
                        'Supports socks5, socks5h, socks4, http, https, host:port:user:pass or host:port formats.'
                      )}
                    </p>
                  </div>

                  <div className='flex items-center justify-between rounded-lg border p-3'>
                    <div>
                      <Label
                        htmlFor='bulk-enabled'
                        className='cursor-pointer text-xs font-medium'
                      >
                        {t('Enabled')}
                      </Label>
                      <p className='text-muted-foreground text-[11px]'>
                        {t(
                          'Disabled proxies keep their URLs but receive no keys.'
                        )}
                      </p>
                    </div>
                    <Switch
                      id='bulk-enabled'
                      checked={bulkEnabled}
                      onCheckedChange={setBulkEnabled}
                    />
                  </div>

                  <Button
                    type='button'
                    className='w-full'
                    disabled={
                      isBulkSaving ||
                      (bulkFileLines !== null
                        ? bulkFileLines.length === 0
                        : !bulkText.trim())
                    }
                    onClick={() => void handleBulkSave()}
                  >
                    {isBulkSaving ? (
                      <>
                        <Loader2 className='me-2 h-4 w-4 animate-spin' />
                        {bulkProgress
                          ? t('Importing {{done}}/{{total}}', {
                              done: bulkProgress.done,
                              total: bulkProgress.total,
                            })
                          : t('Importing...')}
                      </>
                    ) : (
                      <>
                        <Plus className='me-2 h-4 w-4' />
                        {t('Import Proxies')}
                      </>
                    )}
                  </Button>
                </TabsContent>
              </Tabs>
            )}

            {form.id !== undefined && (
              <div className='flex flex-col gap-4 py-2'>
                <div className='flex flex-col gap-2'>
                  <Label htmlFor='proxy-name'>{t('Name')}</Label>
                  <Input
                    id='proxy-name'
                    value={form.name}
                    onChange={(event) =>
                      setForm({ ...form, name: event.target.value })
                    }
                    placeholder={t('Residential DE 01')}
                    autoComplete='off'
                  />
                </div>
                <div className='flex flex-col gap-2'>
                  <Label htmlFor='proxy-url'>{t('URL')}</Label>
                  <Input
                    id='proxy-url'
                    value={form.url}
                    onChange={(event) =>
                      setForm({ ...form, url: event.target.value })
                    }
                    placeholder='http://user:password@host:port, [ipv6]:port, socks5:// or socks5h://...'
                    autoComplete='off'
                    spellCheck={false}
                  />
                </div>
                <div className='flex items-center justify-between rounded-lg border p-3'>
                  <div>
                    <Label
                      htmlFor='proxy-enabled'
                      className='cursor-pointer text-xs font-medium'
                    >
                      {t('Enabled')}
                    </Label>
                    <p className='text-muted-foreground text-[11px]'>
                      {t(
                        'Disabled proxies keep their URLs but receive no keys.'
                      )}
                    </p>
                  </div>
                  <Switch
                    id='proxy-enabled'
                    checked={form.enabled}
                    onCheckedChange={(checked) =>
                      setForm({ ...form, enabled: checked })
                    }
                  />
                </div>
              </div>
            )}
          </div>

          <DialogFooter className='bg-muted/20 flex shrink-0 flex-row items-center justify-end gap-3 border-t px-6 py-4'>
            <Button variant='ghost' onClick={() => setDialogOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button
              disabled={saveMutation.isPending || cfDeploying || isBulkSaving}
              onClick={() => {
                if (proxyTab === 'line' || form.id !== undefined) {
                  submitForm()
                } else if (proxyTab === 'cloudflare') {
                  if (form.url.trim()) {
                    submitForm()
                  } else if (cfAccountId.trim() && cfApiToken.trim()) {
                    void handleDeployWorker()
                  } else {
                    toast.error(
                      t(
                        'Please enter a Worker URL or provide Cloudflare credentials to deploy'
                      )
                    )
                  }
                } else if (proxyTab === 'bulk') {
                  void handleBulkSave()
                }
              }}
            >
              {(saveMutation.isPending || cfDeploying || isBulkSaving) && (
                <Loader2 className='mr-2 h-4 w-4 animate-spin' />
              )}
              {t('Save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title={t('Delete proxy?')}
        desc={t(
          'Deleting a proxy also removes its key assignments. Keys bound to it will use the channel’s default path again.'
        )}
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => {
          if (deleteTarget) {
            deleteMutation.mutate(deleteTarget.id)
          }
        }}
        confirmText={t('Delete')}
      />

      <ConfirmDialog
        open={clearTarget !== null}
        onOpenChange={(open) => {
          if (!open) setClearTarget(null)
        }}
        title={t('Clear assignments?')}
        desc={t(
          'All per-key proxy assignments of “{{name}}” will be removed. Keys will fall back to the channel’s default path.',
          { name: clearTarget?.name }
        )}
        destructive
        isLoading={clearMutation.isPending}
        handleConfirm={() => {
          if (clearTarget) {
            clearMutation.mutate(clearTarget.id)
          }
        }}
        confirmText={t('Clear')}
      />

      <Dialog
        open={detailTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDetailTarget(null)
        }}
      >
        <DialogContent className='max-h-[90vh] w-[95vw] max-w-6xl overflow-y-auto'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <span>{detailTarget?.name || t('Proxy Details')}</span>
              {detailQuery.data?.assigned_keys !== undefined &&
                detailQuery.data.assigned_keys > 0 && (
                  <Badge variant='outline' className='text-xs font-medium'>
                    {detailQuery.data.assigned_keys} / {t('Assigned')}
                  </Badge>
                )}
            </DialogTitle>
            <DialogDescription
              className='truncate font-mono text-xs'
              title={detailTarget?.url}
            >
              {detailTarget?.url}
            </DialogDescription>
          </DialogHeader>

          {(() => {
            if (detailQuery.isLoading) {
              return (
                <div className='text-muted-foreground flex h-32 items-center justify-center text-sm'>
                  <Loader2 className='mr-2 h-4 w-4 animate-spin' />
                  {t('Loading details...')}
                </div>
              )
            }
            if (detailQuery.data) {
              const latency = detailQuery.data.proxy.latency_ms ?? 0
              let latencyBadgeClass = 'text-rose-600 border-rose-500/40'
              let latencyLabel = t('Slow')
              if (latency < 400) {
                latencyBadgeClass = 'text-emerald-600 border-emerald-500/40'
                latencyLabel = t('Fast')
              } else if (latency < 900) {
                latencyBadgeClass = 'text-amber-600 border-amber-500/40'
                latencyLabel = t('Medium')
              }
              return (
                <div className='flex flex-col gap-4 py-2'>
                  {/* Stat Cards */}
                  <div className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
                    <div className='bg-muted/20 rounded-lg border p-3'>
                      <div className='text-muted-foreground text-xs font-medium'>
                        {t('Latency')}
                      </div>
                      <div className='mt-1 flex items-center gap-1.5 font-mono text-base font-bold'>
                        <span>
                          {detailQuery.data.proxy.latency_ms
                            ? `${detailQuery.data.proxy.latency_ms} ms`
                            : '-'}
                        </span>
                        {latency > 0 ? (
                          <Badge
                            variant='outline'
                            className={cn(
                              'text-[10px] px-1 py-0',
                              latencyBadgeClass
                            )}
                          >
                            {latencyLabel}
                          </Badge>
                        ) : null}
                      </div>
                    </div>
                    <div className='bg-muted/20 rounded-lg border p-3'>
                      <div className='text-muted-foreground text-xs font-medium'>
                        {t('Egress IP & Location')}
                      </div>
                      <div className='mt-1 flex items-center gap-1.5 truncate font-mono text-sm font-semibold'>
                        {detailQuery.data.proxy.country_code ? (
                          <img
                            src={`https://flagcdn.com/20x15/${detailQuery.data.proxy.country_code.toLowerCase()}.png`}
                            alt={detailQuery.data.proxy.country_code}
                            className='inline-block h-3.5 w-auto shrink-0 rounded-xs shadow-xs'
                          />
                        ) : null}
                        <span title={detailQuery.data.proxy.egress_ip}>
                          {detailQuery.data.proxy.egress_ip || '-'}
                        </span>
                      </div>
                      {(detailQuery.data.proxy.country_name ||
                        detailQuery.data.proxy.city ||
                        detailQuery.data.proxy.isp) && (
                        <div
                          className='text-muted-foreground mt-0.5 truncate text-[11px]'
                          title={(() => {
                            let location = ''
                            if (detailQuery.data.proxy.city) {
                              location += `${detailQuery.data.proxy.city}, `
                            }
                            location +=
                              detailQuery.data.proxy.country_name || ''
                            if (detailQuery.data.proxy.isp) {
                              location += ` (${detailQuery.data.proxy.isp})`
                            }
                            return location.trim()
                          })()}
                        >
                          {[
                            detailQuery.data.proxy.city,
                            detailQuery.data.proxy.country_name,
                            detailQuery.data.proxy.isp,
                          ]
                            .filter(Boolean)
                            .join(' · ')}
                        </div>
                      )}
                    </div>
                    <div className='bg-muted/20 rounded-lg border p-3'>
                      <div className='text-muted-foreground text-xs font-medium'>
                        {t('Protocol / Type')}
                      </div>
                      <div className='mt-1 text-sm font-semibold'>
                        {getProxyProtocol(detailQuery.data.proxy) ? (
                          <Badge
                            variant='outline'
                            className='font-mono text-xs uppercase'
                          >
                            {getProxyProtocol(detailQuery.data.proxy)}
                          </Badge>
                        ) : null}
                      </div>
                    </div>
                    <div className='bg-muted/20 rounded-lg border p-3'>
                      <div className='text-muted-foreground text-xs font-medium'>
                        {t('Status & Keys')}
                      </div>
                      <div className='mt-1 flex items-center justify-between'>
                        <div className='font-mono text-base font-bold'>
                          {detailQuery.data.assigned_keys} {t('Keys')}
                        </div>
                        {detailQuery.data.proxy.enabled ? (
                          <span className='text-xs font-semibold text-emerald-600 dark:text-emerald-400'>
                            {t('Enabled')}
                          </span>
                        ) : (
                          <span className='text-destructive text-xs font-semibold'>
                            {t('Disabled')}
                          </span>
                        )}
                      </div>
                    </div>
                  </div>

                  {/* 30 Day Usage Chart */}
                  <div className='rounded-lg border p-4'>
                    <div className='text-muted-foreground mb-3 text-xs font-semibold tracking-wider uppercase'>
                      {t('Last 30 Days Data Transfer (MB)')}
                    </div>
                    <div className='h-44 w-full'>
                      <ResponsiveContainer width='100%' height='100%'>
                        <AreaChart
                          data={detailQuery.data.usage_history}
                          margin={{ top: 5, right: 10, left: -20, bottom: 0 }}
                        >
                          <CartesianGrid
                            strokeDasharray='3 3'
                            className='stroke-muted'
                          />
                          <XAxis
                            dataKey='date'
                            tick={{ fontSize: 10 }}
                            tickLine={false}
                          />
                          <YAxis
                            tick={{ fontSize: 10 }}
                            unit='M'
                            tickLine={false}
                          />
                          <ChartTooltip
                            formatter={(val: unknown) => [
                              `${Number(val).toFixed(2)} MB`,
                              t('Usage'),
                            ]}
                          />
                          <Area
                            type='monotone'
                            dataKey='mb'
                            stroke='#3b82f6'
                            fill='#3b82f6'
                            fillOpacity={0.2}
                          />
                        </AreaChart>
                      </ResponsiveContainer>
                    </div>
                  </div>

                  {/* Assigned Keys Table */}
                  <div className='rounded-lg border p-4'>
                    <div className='mb-2 flex items-center justify-between'>
                      <div className='text-muted-foreground text-xs font-semibold tracking-wider uppercase'>
                        {t('Assigned Channels and Keys')}
                      </div>
                      {detailQuery.data.assigned_keys > 0 && (
                        <Button
                          size='sm'
                          variant='outline'
                          className='text-destructive border-destructive/30 hover:bg-destructive/10 h-7 text-xs'
                          disabled={unassignMutation.isPending}
                          onClick={() => {
                            if (detailTarget) {
                              unassignMutation.mutate(detailTarget.id)
                            }
                          }}
                        >
                          {unassignMutation.isPending ? (
                            <Loader2 className='mr-1.5 h-3 w-3 animate-spin' />
                          ) : (
                            <Trash2 className='mr-1.5 h-3 w-3' />
                          )}
                          {t('Unassign')}
                        </Button>
                      )}
                    </div>
                    {detailQuery.data.assignments.length === 0 ? (
                      <p className='text-muted-foreground py-3 text-center text-xs'>
                        {t(
                          'This proxy is not currently assigned to any channel key.'
                        )}
                      </p>
                    ) : (
                      <div className='max-h-48 overflow-y-auto'>
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead className='text-xs'>
                                {t('Channel Name')}
                              </TableHead>
                              <TableHead className='text-xs'>
                                {t('Channel ID')}
                              </TableHead>
                              <TableHead className='text-xs'>
                                {t('Key Index')}
                              </TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {detailQuery.data.assignments.map((item) => (
                              <TableRow
                                key={`${item.channel_id}-${item.key_index}`}
                              >
                                <TableCell className='text-xs font-medium'>
                                  {item.channel_name || `#${item.channel_id}`}
                                </TableCell>
                                <TableCell className='text-muted-foreground font-mono text-xs'>
                                  #{item.channel_id}
                                </TableCell>
                                <TableCell className='font-mono text-xs'>
                                  {t('Key')} #{item.key_index + 1}
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>
                    )}
                  </div>
                </div>
              )
            }
            return null
          })()}

          <DialogFooter>
            <Button variant='outline' onClick={() => setDetailTarget(null)}>
              {t('Close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Bulk Operations Toolbar */}
      {selectedProxyIds.length > 0 && (
        <div className='bg-background/95 fixed inset-x-3 bottom-3 z-50 mx-auto max-w-2xl rounded-2xl border p-2 shadow-xl backdrop-blur sm:bottom-6'>
          <div className='flex [scrollbar-width:none] items-center gap-2 overflow-x-auto whitespace-nowrap [-ms-overflow-style:none] [&::-webkit-scrollbar]:hidden'>
            <span className='shrink-0 px-1.5 text-xs font-medium'>
              {t('{{count}} proxies selected', {
                count: selectedProxyIds.length,
              })}
            </span>
            <Button
              size='sm'
              variant='outline'
              className='h-8 shrink-0 text-xs'
              disabled={isBatchTesting || testingId !== null}
              onClick={handleBatchTest}
            >
              {isBatchTesting ? (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              ) : (
                <Gauge className='mr-1.5 h-3.5 w-3.5' />
              )}
              {t('Batch Test')}
            </Button>
            <Button
              size='sm'
              variant='outline'
              className='h-8 shrink-0 text-xs'
              disabled={isBatchRenaming}
              onClick={() => {
                setBatchNameValue('')
                setBatchNameDialogOpen(true)
              }}
            >
              <Pencil className='mr-1.5 h-3.5 w-3.5' />
              {t('Batch Rename')}
            </Button>
            <Button
              size='sm'
              variant='destructive'
              className='h-8 shrink-0 text-xs'
              disabled={isBatchDeleting}
              onClick={() => setBatchDeleteDialogOpen(true)}
            >
              <Trash2 className='mr-1.5 h-3.5 w-3.5' />
              {t('Batch Delete')}
            </Button>
            <Button
              size='sm'
              variant='ghost'
              className='h-8 shrink-0 text-xs'
              onClick={() => setSelectedProxyIds([])}
            >
              {t('Clear')}
            </Button>
          </div>
        </div>
      )}

      {/* Channel Detail Dialog */}
      <Dialog
        open={detailChannelId !== null}
        onOpenChange={(open) => {
          if (!open) {
            setDetailChannelId(null)
            setAssignmentsPage(1)
            setPublicPage(1)
          }
        }}
      >
        <DialogContent className='flex max-h-[88vh] w-[96vw] max-w-3xl flex-col overflow-hidden p-0 sm:max-h-[85vh] sm:w-full'>
          <DialogHeader className='shrink-0 border-b p-5 pb-3 sm:p-6'>
            <DialogTitle>
              {channelDetailData?.channel.name || t('Channel detail')}
            </DialogTitle>
            <DialogDescription>
              #{channelDetailData?.channel.id ?? detailChannelId}
              {channelDetailData
                ? ` · ${t('Type {{type}}', { type: channelDetailData.channel.type })} · ${t(
                    '{{count}} keys',
                    { count: channelDetailData.channel.multi_key_size || 0 }
                  )}`
                : ''}
            </DialogDescription>
          </DialogHeader>
          <div className='flex-1 space-y-5 overflow-y-auto p-5 sm:p-6'>
            {channelDetailQuery.isLoading && (
              <div className='text-muted-foreground flex h-24 items-center justify-center'>
                <Loader2 className='me-2 size-4 animate-spin' />
                {t('Loading')}
              </div>
            )}
            {channelDetailQuery.isError && (
              <p className='border-destructive/40 bg-destructive/5 rounded-lg border p-4 text-sm'>
                {t('Channels could not be loaded')}
              </p>
            )}
            {channelDetailData && (
              <>
                {[65, 68, 69].includes(channelDetailData.channel.type) &&
                  publicListsQuery.isError && (
                    <p className='text-muted-foreground rounded-lg border border-dashed p-3 text-xs'>
                      {t('Proxy lists could not be loaded')}
                    </p>
                  )}
                {[65, 68, 69].includes(channelDetailData.channel.type) &&
                  publicListsQuery.data && (
                    <PublicProxyLists
                      data={publicListsQuery.data}
                      busy={publicListsQuery.isFetching}
                      onPageChange={setPublicPage}
                    />
                  )}
                <section className='space-y-2'>
                  <h3 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                    {t('Assigned proxies')}
                  </h3>
                  {channelDetailData.psiphon?.enabled && (
                    <div className='space-y-3'>
                      {/* Embedded Pure-Go VPNGate Multi-Tunnel Pool (Zero External Binaries, Zero Extra Ports) */}
                      <div className='border-border/60 bg-muted/20 flex flex-col gap-3 rounded-xl border p-4'>
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <div className='flex flex-wrap items-center gap-2'>
                            <span className='text-sm font-medium'>
                              {t('VPNGate Backup Tunnel Pool')}
                            </span>
                            <Badge
                              variant='outline'
                              className={cn(
                                (channelDetailData.vpngate?.active_slots ?? 0) >
                                  0
                                  ? 'border-emerald-500/40 text-emerald-600'
                                  : 'text-amber-600'
                              )}
                            >
                              {channelDetailData.vpngate?.active_slots ?? 0} /{' '}
                              {channelDetailData.vpngate?.target_slots ?? '—'}{' '}
                              {t('Active')}
                            </Badge>
                            {(channelDetailData.vpngate?.warming_slots ?? 0) >
                              0 && (
                              <Badge
                                variant='secondary'
                                className='text-[10px]'
                              >
                                {channelDetailData.vpngate?.warming_slots}{' '}
                                {t('Warming')}
                              </Badge>
                            )}
                            <span className='text-muted-foreground text-xs'>
                              (
                              {channelDetailData.vpngate?.total_candidates ?? 0}{' '}
                              {t('candidates')})
                            </span>
                          </div>
                          <Button
                            size='sm'
                            variant='outline'
                            onClick={async () => {
                              try {
                                const res = await refreshVPNGateFeed()
                                if (res.success) {
                                  toast.success(
                                    t('VPNGate server list refreshed')
                                  )
                                  void channelDetailQuery.refetch()
                                } else {
                                  toast.error(
                                    res.message ||
                                      t('Failed to refresh VPNGate')
                                  )
                                }
                              } catch {
                                toast.error(t('Failed to refresh VPNGate'))
                              }
                            }}
                          >
                            <RefreshCw className='mr-1.5 h-3.5 w-3.5' />
                            {t('Refresh Feed')}
                          </Button>
                        </div>

                        {channelDetailData.vpngate?.last_error && (
                          <p className='text-xs text-amber-600'>
                            {channelDetailData.vpngate.last_error}
                          </p>
                        )}

                        {channelDetailData.vpngate?.slots &&
                        channelDetailData.vpngate.slots.length > 0 ? (
                          <div className='bg-background/80 max-h-64 overflow-y-auto rounded-md border'>
                            <Table aria-label={t('VPNGate Backup Tunnel Pool')}>
                              <TableHeader>
                                <TableRow>
                                  <TableHead className='w-14'>#</TableHead>
                                  <TableHead>{t('Exit IP')}</TableHead>
                                  <TableHead>{t('Region')}</TableHead>
                                  <TableHead className='text-right'>
                                    {t('Latency')}
                                  </TableHead>
                                  <TableHead>{t('Status')}</TableHead>
                                </TableRow>
                              </TableHeader>
                              <TableBody>
                                {channelDetailData.vpngate.slots.map((slot) => {
                                  let slotStatusClass =
                                    'border-destructive/40 text-destructive'
                                  let slotStatusLabel = t('Error')
                                  if (slot.status === 'connected') {
                                    slotStatusClass =
                                      'border-emerald-500/40 text-emerald-600'
                                    slotStatusLabel = t('Connected')
                                  } else if (slot.status === 'warming') {
                                    slotStatusClass = 'text-amber-600'
                                    slotStatusLabel = t('Warming')
                                  } else if (slot.status === 'degraded') {
                                    slotStatusLabel = t('Degraded')
                                  }
                                  return (
                                    <TableRow key={slot.slot_index}>
                                      <TableCell className='font-mono text-xs'>
                                        #{slot.slot_index + 1}
                                      </TableCell>
                                      <TableCell className='font-mono text-xs'>
                                        {slot.egress_ip || slot.ip || '—'}
                                      </TableCell>
                                      <TableCell className='text-xs'>
                                        {slot.country || '—'}
                                      </TableCell>
                                      <TableCell className='text-right font-mono text-xs'>
                                        {slot.latency_ms > 0
                                          ? `${slot.latency_ms}ms`
                                          : '—'}
                                      </TableCell>
                                      <TableCell>
                                        <Badge
                                          variant='outline'
                                          className={cn(
                                            'text-[10px]',
                                            slotStatusClass
                                          )}
                                          title={slot.last_error || slot.status}
                                        >
                                          {slotStatusLabel}
                                        </Badge>
                                        {slot.cooldown_sec > 0 && (
                                          <span className='ml-1 text-[10px] text-amber-600'>
                                            ({slot.cooldown_sec}s)
                                          </span>
                                        )}
                                      </TableCell>
                                    </TableRow>
                                  )
                                })}
                              </TableBody>
                            </Table>
                          </div>
                        ) : (
                          <p className='text-muted-foreground text-xs'>
                            {t(
                              'Warming embedded VPNGate tunnels in-process...'
                            )}
                          </p>
                        )}
                      </div>

                      {/* Psiphon Standby / Fallback Tunnel (kept strictly separate from VPNGate) */}
                      <div className='border-border/60 bg-muted/20 flex flex-col gap-3 rounded-xl border p-4'>
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <div className='flex flex-wrap items-center gap-2'>
                            <span className='text-sm font-medium'>
                              {t('Psiphon Primary Tunnel Pool')}
                            </span>
                            <Badge
                              variant='outline'
                              className={cn(psiphonBadgeClass)}
                            >
                              {psiphonStatusLabel}
                            </Badge>
                          </div>
                          <Button
                            size='sm'
                            variant='outline'
                            disabled={psiphonRotateMutation.isPending}
                            onClick={() =>
                              psiphonRotateMutation.mutate(
                                channelDetailData.channel.id
                              )
                            }
                          >
                            {psiphonRotateMutation.isPending ? (
                              <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                            ) : (
                              <RefreshCw className='mr-1.5 h-3.5 w-3.5' />
                            )}
                            {t('Rotate Exit IP')}
                          </Button>
                        </div>
                        {(() => {
                          const exits = channelDetailData.psiphon.exits ?? []
                          return (
                            <>
                              <div className='bg-background/80 max-h-64 overflow-y-auto rounded-md border'>
                                <Table
                                  aria-label={t('Psiphon Primary Tunnel Pool')}
                                >
                                  <TableHeader>
                                    <TableRow>
                                      <TableHead className='w-14'>#</TableHead>
                                      <TableHead>{t('Exit IP')}</TableHead>
                                      <TableHead>{t('Region')}</TableHead>
                                      <TableHead className='text-right'>
                                        {t('Latency')}
                                      </TableHead>
                                      <TableHead>{t('Status')}</TableHead>
                                    </TableRow>
                                  </TableHeader>
                                  <TableBody>
                                    {exits.map((exit, index) => (
                                      <TableRow
                                        key={`${exit.index}:${exit.egress_ip}`}
                                      >
                                        <TableCell className='font-mono text-xs'>
                                          #{index + 1}
                                        </TableCell>
                                        <TableCell className='font-mono text-xs'>
                                          {exit.egress_ip}
                                        </TableCell>
                                        <TableCell className='text-xs'>
                                          {exit.region ||
                                            channelDetailData.psiphon?.region ||
                                            '—'}
                                        </TableCell>
                                        <TableCell className='text-right font-mono text-xs'>
                                          {exit.latency_ms &&
                                          exit.latency_ms > 0
                                            ? `${exit.latency_ms} ms`
                                            : '—'}
                                        </TableCell>
                                        <TableCell>
                                          <Badge
                                            variant='outline'
                                            className='border-emerald-500/40 text-[10px] text-emerald-600'
                                          >
                                            {t('Connected')}
                                          </Badge>
                                        </TableCell>
                                      </TableRow>
                                    ))}
                                    {exits.length === 0 && (
                                      <TableRow>
                                        <TableCell
                                          colSpan={5}
                                          className='text-muted-foreground text-xs'
                                        >
                                          {psiphonCount > 0
                                            ? t('Measuring tunnel exits...')
                                            : t('No observed tunnel exits yet')}
                                        </TableCell>
                                      </TableRow>
                                    )}
                                  </TableBody>
                                </Table>
                              </div>
                              <p className='text-muted-foreground text-xs'>
                                {psiphonCount} {t('tunnels')}
                                {psiphonCount > 0
                                  ? ` · ${t(
                                      '{{observed}} of {{total}} tunnel exits observed',
                                      {
                                        observed: exits.length,
                                        total: psiphonCount,
                                      }
                                    )}`
                                  : ''}
                              </p>
                              {exits.length === 0 &&
                                psiphonCount > 0 &&
                                channelDetailData.psiphon.egress_ip && (
                                  <p className='text-muted-foreground text-xs'>
                                    {t('Last measured exit')}:{' '}
                                    {channelDetailData.psiphon.egress_ip}
                                    {channelDetailData.psiphon.region
                                      ? ` (${channelDetailData.psiphon.region})`
                                      : ''}
                                  </p>
                                )}
                            </>
                          )
                        })()}
                        {channelDetailData.psiphon.last_error && (
                          <p className='text-muted-foreground text-xs'>
                            {channelDetailData.psiphon.last_error}
                          </p>
                        )}
                      </div>
                    </div>
                  )}
                  {channelDetailData.warp?.enabled && (
                    <div className='border-border/60 bg-muted/20 flex flex-col gap-3 rounded-xl border p-4'>
                      <div className='flex flex-wrap items-center justify-between gap-2'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <span className='text-sm font-medium'>
                            {t('WARP Tunnel (Userspace WireGuard)')}
                          </span>
                          <Badge
                            variant='outline'
                            className={cn(warpBadgeClass)}
                          >
                            {warpStatusLabel}
                          </Badge>
                        </div>
                      </div>
                      <div className='bg-background/80 max-h-64 overflow-y-auto rounded-md border'>
                        <Table
                          aria-label={t('WARP Tunnel (Userspace WireGuard)')}
                        >
                          <TableHeader>
                            <TableRow>
                              <TableHead className='w-14'>#</TableHead>
                              <TableHead>{t('Exit IP')}</TableHead>
                              <TableHead>{t('Region')}</TableHead>
                              <TableHead className='text-right'>
                                {t('Latency')}
                              </TableHead>
                              <TableHead>{t('Status')}</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            <TableRow>
                              <TableCell className='font-mono text-xs'>
                                #1
                              </TableCell>
                              <TableCell className='font-mono text-xs'>
                                {channelDetailData.warp.egress_ip || '—'}
                              </TableCell>
                              <TableCell className='text-xs'>—</TableCell>
                              <TableCell className='text-right font-mono text-xs'>
                                —
                              </TableCell>
                              <TableCell>
                                <Badge
                                  variant='outline'
                                  className={cn('text-[10px]', warpBadgeClass)}
                                >
                                  {warpStatusLabel}
                                </Badge>
                              </TableCell>
                            </TableRow>
                          </TableBody>
                        </Table>
                      </div>
                      {channelDetailData.warp.last_error && (
                        <p className='text-xs text-amber-600'>
                          {channelDetailData.warp.last_error}
                        </p>
                      )}
                    </div>
                  )}
                  {!channelDetailData.psiphon?.enabled &&
                    channelDetailData.assignments.length === 0 && (
                      <p className='border-border/70 text-muted-foreground rounded-lg border border-dashed p-4 text-center text-xs'>
                        {t(
                          'No proxies assigned to this channel yet. Use "Assign evenly" or "Rebalance All".'
                        )}
                      </p>
                    )}
                  {!channelDetailData.psiphon?.enabled &&
                    channelDetailData.assignments.length > 0 && (
                      <div className='border-border/60 overflow-x-auto rounded-lg border'>
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>{t('Proxy')}</TableHead>
                              <TableHead>{t('Egress')}</TableHead>
                              <TableHead>{t('Latency')}</TableHead>
                              <TableHead>{t('Last test')}</TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {channelDetailData.assignments.map((assignment) => {
                              return (
                                <TableRow
                                  key={`${assignment.key_index}:${assignment.proxy_id}`}
                                >
                                  <TableCell>
                                    <div className='flex flex-wrap items-center gap-1.5'>
                                      <span className='text-muted-foreground font-mono text-[10px]'>
                                        #{assignment.proxy_id}
                                      </span>
                                      <span className='font-medium'>
                                        {assignment.proxy_name}
                                      </span>
                                    </div>
                                    <div
                                      className='text-muted-foreground max-w-[260px] truncate font-mono text-[10px]'
                                      title={assignment.proxy_url}
                                    >
                                      {assignment.proxy_url}
                                    </div>
                                    {assignment.country_name && (
                                      <div className='text-muted-foreground text-[10px]'>
                                        {assignment.country_name}
                                        {assignment.country_code
                                          ? ` (${assignment.country_code})`
                                          : ''}
                                      </div>
                                    )}
                                  </TableCell>
                                  <TableCell className='font-mono text-[10px]'>
                                    {assignment.egress_ip || '-'}
                                  </TableCell>
                                  <TableCell className='font-mono text-[10px]'>
                                    {assignment.latency_ms > 0
                                      ? `${assignment.latency_ms} ms`
                                      : '-'}
                                  </TableCell>
                                  <TableCell>
                                    {(() => {
                                      let testBadgeVariant:
                                        | 'secondary'
                                        | 'destructive'
                                        | 'outline' = 'outline'
                                      if (
                                        assignment.last_test_status === 'ok'
                                      ) {
                                        testBadgeVariant = 'secondary'
                                      } else if (
                                        assignment.last_test_status === 'fail'
                                      ) {
                                        testBadgeVariant = 'destructive'
                                      }
                                      const statusLabel =
                                        assignment.last_test_status ===
                                        'rate_limited'
                                          ? t('Rate limited (429)')
                                          : assignment.last_test_status ||
                                            t('Not tested')
                                      return (
                                        <Badge
                                          variant={testBadgeVariant}
                                          className={cn(
                                            'text-[10px]',
                                            assignment.last_test_status ===
                                              'rate_limited' &&
                                              'border-amber-500/50 text-amber-600 dark:text-amber-400'
                                          )}
                                          title={
                                            assignment.last_test_error ||
                                            undefined
                                          }
                                        >
                                          {statusLabel}
                                        </Badge>
                                      )
                                    })()}
                                    {assignment.last_tested_at > 0 && (
                                      <div className='text-muted-foreground text-[9px]'>
                                        {formatTimestampRelative(
                                          assignment.last_tested_at
                                        )}
                                      </div>
                                    )}
                                  </TableCell>
                                </TableRow>
                              )
                            })}
                          </TableBody>
                        </Table>
                      </div>
                    )}
                  {assignmentsPageCount > 1 && (
                    <div className='flex items-center justify-between gap-2 px-1 pt-1'>
                      <p className='text-muted-foreground text-[10px] tabular-nums'>
                        {t('Page {{page}} / {{total}} · {{count}} proxies', {
                          page: channelDetailData.assignments_page,
                          total: assignmentsPageCount,
                          count: channelDetailData.assignments_total,
                        })}
                      </p>
                      <div className='flex items-center gap-1'>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={assignmentsPage <= 1}
                          onClick={() =>
                            setAssignmentsPage((p) => Math.max(1, p - 1))
                          }
                          className='h-7 text-[10px]'
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={assignmentsPage >= assignmentsPageCount}
                          onClick={() =>
                            setAssignmentsPage((p) =>
                              Math.min(assignmentsPageCount, p + 1)
                            )
                          }
                          className='h-7 text-[10px]'
                        >
                          {t('Next')}
                        </Button>
                      </div>
                    </div>
                  )}
                </section>

                <section className='space-y-2'>
                  <div className='flex items-center justify-between gap-2'>
                    <h3 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                      {t('Channel event log')}
                    </h3>
                    <Button
                      size='sm'
                      variant='outline'
                      className='h-7 text-[10px]'
                      disabled={
                        clearEventsMutation.isPending ||
                        channelDetailData.events.length === 0
                      }
                      onClick={() =>
                        clearEventsMutation.mutate({
                          channelId: channelDetailData.channel.id,
                        })
                      }
                    >
                      <Trash2 className='mr-1 h-3 w-3' />
                      {t('Clear event log')}
                    </Button>
                  </div>
                  {channelDetailData.events.length === 0 ? (
                    <p className='border-border/70 text-muted-foreground rounded-lg border border-dashed p-4 text-center text-xs'>
                      {t('No events yet')}
                    </p>
                  ) : (
                    <ul className='max-h-56 space-y-1.5 overflow-y-auto pe-1'>
                      {channelDetailData.events.map((event) => (
                        <li
                          key={event.id}
                          className='border-border/50 bg-muted/30 flex items-start gap-2 rounded-md border px-2 py-1.5 text-[11px]'
                        >
                          <Badge
                            variant={eventKindBadgeVariant(event.kind)}
                            className='mt-0.5 shrink-0 text-[9px]'
                          >
                            {eventKindLabel(event.kind, t)}
                          </Badge>
                          <span className='min-w-0 flex-1 break-words'>
                            {event.message}
                          </span>
                          <span className='text-muted-foreground shrink-0 text-[9px] tabular-nums'>
                            {formatTimestampRelative(event.created_at)}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>

                <section className='space-y-2'>
                  <div className='flex items-center justify-between gap-2'>
                    <h3 className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                      {t('Global pool events')}
                    </h3>
                    <Button
                      size='sm'
                      variant='outline'
                      className='h-7 text-[10px]'
                      disabled={
                        clearEventsMutation.isPending ||
                        channelDetailData.global_events.length === 0
                      }
                      onClick={() =>
                        clearEventsMutation.mutate({
                          channelId: channelDetailData.channel.id,
                          all: true,
                        })
                      }
                    >
                      <Trash2 className='mr-1 h-3 w-3' />
                      {t('Clear all events')}
                    </Button>
                  </div>
                  {channelDetailData.global_events.length === 0 ? (
                    <p className='border-border/70 text-muted-foreground rounded-lg border border-dashed p-4 text-center text-xs'>
                      {t('No events yet')}
                    </p>
                  ) : (
                    <ul className='max-h-40 space-y-1.5 overflow-y-auto pe-1'>
                      {channelDetailData.global_events.map((event) => (
                        <li
                          key={event.id}
                          className='border-border/50 bg-muted/30 flex items-start gap-2 rounded-md border px-2 py-1.5 text-[11px]'
                        >
                          <Badge
                            variant={eventKindBadgeVariant(event.kind)}
                            className='mt-0.5 shrink-0 text-[9px]'
                          >
                            {eventKindLabel(event.kind, t)}
                          </Badge>
                          <span className='min-w-0 flex-1 break-words'>
                            {event.message}
                          </span>
                          <span className='text-muted-foreground shrink-0 text-[9px] tabular-nums'>
                            {formatTimestampRelative(event.created_at)}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              </>
            )}
          </div>
        </DialogContent>
      </Dialog>

      {/* Batch Rename Dialog */}
      <Dialog open={batchNameDialogOpen} onOpenChange={setBatchNameDialogOpen}>
        <DialogContent className='max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('Batch Rename')}</DialogTitle>
            <DialogDescription>
              {t(
                'Enter base name for {{count}} proxies. Sequence numbers will be appended automatically if multiple are selected.',
                {
                  count: selectedProxyIds.length,
                }
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-2 py-2'>
            <Label htmlFor='batch-proxy-name'>{t('New Name')}</Label>
            <Input
              id='batch-proxy-name'
              placeholder={t('e.g., Proxy-TR')}
              value={batchNameValue}
              onChange={(e) => setBatchNameValue(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  void handleBatchRename()
                }
              }}
            />
          </div>
          <DialogFooter>
            <Button
              variant='outline'
              onClick={() => setBatchNameDialogOpen(false)}
            >
              {t('Cancel')}
            </Button>
            <Button
              disabled={isBatchRenaming || !batchNameValue.trim()}
              onClick={handleBatchRename}
            >
              {isBatchRenaming && (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              )}
              {t('Save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete ALL Proxies ConfirmDialog */}
      <ConfirmDialog
        open={deleteAllOpen}
        onOpenChange={setDeleteAllOpen}
        title={t('Delete ALL proxies?')}
        desc={t(
          'This will delete all {{count}} proxies in the pool and remove every key assignment bound to them. This cannot be undone.',
          { count: totalProxies }
        )}
        destructive
        isLoading={deleteAllMutation.isPending}
        handleConfirm={() => deleteAllMutation.mutate()}
        confirmText={t('Delete everything')}
      />

      {/* Manual Assign Dialog */}
      <ManualAssignDialog
        open={manualAssignTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setManualAssignTarget(null)
          }
        }}
        channelId={manualAssignTarget}
        channelName={
          (channelsQuery.data ?? []).find((ch) => ch.id === manualAssignTarget)
            ?.name ?? `#${manualAssignTarget ?? ''}`
        }
        isSubmitting={manualAssignMutation.isPending}
        onSubmit={(proxyIds) => {
          if (manualAssignTarget === null) return
          manualAssignMutation.mutate({
            channelId: manualAssignTarget,
            proxyIds,
          })
        }}
      />

      {/* Batch Delete ConfirmDialog */}
      <ConfirmDialog
        open={batchDeleteDialogOpen}
        onOpenChange={setBatchDeleteDialogOpen}
        title={t('Delete selected proxies?')}
        desc={t(
          '{{count}} proxies will be deleted. Keys assigned to these proxies will revert to the default route.',
          { count: selectedProxyIds.length }
        )}
        destructive
        isLoading={isBatchDeleting}
        handleConfirm={handleBatchDelete}
        confirmText={t('Delete')}
      />
    </>
  )
}

function ManualAssignDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  channelId: number | null
  channelName: string
  isSubmitting: boolean
  onSubmit: (proxyIds: number[]) => void
}) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [debounced, setDebounced] = useState('')
  const [page, setPage] = useState(1)
  const [selection, setSelection] = useState<number[]>([])

  useEffect(() => {
    const handler = setTimeout(() => setDebounced(query.trim()), 250)
    return () => clearTimeout(handler)
  }, [query])

  useEffect(() => {
    if (props.open) {
      setQuery('')
      setDebounced('')
      setPage(1)
      setSelection([])
    }
  }, [props.open])

  const { data, isLoading } = useQuery({
    queryKey: ['manual-assign', debounced, page],
    queryFn: async () => {
      const res = await listProxies({
        page,
        page_size: 20,
        keyword: debounced || undefined,
        status: 'enabled',
      })
      if (!res.success) {
        throw new Error(res.message || 'failed to load proxies')
      }
      return res.data
    },
    enabled: props.open,
    placeholderData: (previous) => previous,
  })

  const rows: ProxyPoolProxy[] = Array.isArray(data)
    ? data
    : (data?.items ?? [])
  const total = Array.isArray(data) ? data.length : (data?.total ?? 0)
  const totalPages = Math.max(1, Math.ceil(total / 20))

  const toggle = (id: number, checked: boolean) => {
    setSelection((prev) =>
      checked ? [...prev, id] : prev.filter((x) => x !== id)
    )
  }
  const toggleAllOnPage = (checked: boolean) => {
    const pageIds = rows.map((proxy) => proxy.id)
    setSelection((prev) =>
      checked
        ? [...new Set([...prev, ...pageIds])]
        : prev.filter((id) => !pageIds.includes(id))
    )
  }
  const allOnPageSelected =
    rows.length > 0 && rows.every((proxy) => selection.includes(proxy.id))

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='max-w-2xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Manual assignment - {{name}}', { name: props.channelName })}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Choose the proxies to bind. This REPLACES all current assignments for this channel.'
            )}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-1.5'>
          <Label htmlFor='manual-assign-search'>{t('Search proxies')}</Label>
          <div className='relative'>
            <Input
              id='manual-assign-search'
              placeholder={t('Name, URL or egress IP…')}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              autoFocus
            />
            {isLoading && (
              <Loader2 className='text-muted-foreground absolute end-2.5 top-2.5 size-4 animate-spin' />
            )}
          </div>
        </div>

        <div className='border-border/60 max-h-80 overflow-y-auto rounded-lg border'>
          {rows.length === 0 ? (
            <p className='text-muted-foreground p-6 text-center text-xs'>
              {isLoading
                ? t('Loading')
                : t('No enabled proxies match this search.')}
            </p>
          ) : (
            <div className='divide-border/50 divide-y'>
              <div className='flex items-center gap-2 px-3 py-2'>
                <Checkbox
                  checked={allOnPageSelected}
                  onCheckedChange={(checked) =>
                    toggleAllOnPage(Boolean(checked))
                  }
                  aria-label={t('Select all on this page')}
                />
                <span className='text-muted-foreground text-xs'>
                  {selection.length > 0
                    ? t('{{count}} selected', { count: selection.length })
                    : t('Select proxies')}
                </span>
              </div>
              {rows.map((proxy) => (
                <label
                  key={proxy.id}
                  className='hover:bg-muted/40 flex cursor-pointer items-center gap-2 px-3 py-2'
                >
                  <Checkbox
                    checked={selection.includes(proxy.id)}
                    onCheckedChange={(checked) =>
                      toggle(proxy.id, Boolean(checked))
                    }
                    aria-label={proxy.name}
                  />
                  <span className='min-w-0 flex-1'>
                    <span className='block truncate text-xs font-medium'>
                      {proxy.name}
                    </span>
                    <span className='text-muted-foreground block truncate font-mono text-[10px]'>
                      {proxy.url}
                    </span>
                  </span>
                  {proxy.egress_ip && (
                    <span className='text-muted-foreground shrink-0 font-mono text-[10px]'>
                      {proxy.egress_ip}
                    </span>
                  )}
                </label>
              ))}
            </div>
          )}
        </div>

        {totalPages > 1 && (
          <div className='flex items-center justify-between gap-2'>
            <p className='text-muted-foreground text-[11px] tabular-nums'>
              {t('Page {{page}} of {{total}} · {{count}} enabled proxies', {
                page,
                total: totalPages,
                count: total,
              })}
            </p>
            <div className='flex items-center gap-1'>
              <Button
                size='sm'
                variant='outline'
                className='h-7 text-xs'
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                {t('Previous')}
              </Button>
              <Button
                size='sm'
                variant='outline'
                className='h-7 text-xs'
                disabled={page >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
              >
                {t('Next')}
              </Button>
            </div>
          </div>
        )}

        <DialogFooter>
          <Button variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button
            disabled={selection.length === 0 || props.isSubmitting}
            onClick={() => props.onSubmit(selection)}
          >
            {props.isSubmitting && (
              <Loader2 className='mr-1.5 h-4 w-4 animate-spin' />
            )}
            {t('Assign {{count}} proxies', { count: selection.length })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function eventKindBadgeVariant(
  kind: string
): 'default' | 'secondary' | 'destructive' | 'outline' {
  switch (kind) {
    case 'cooldown_429':
    case 'switch_429':
    case 'psiphon_rotate_429':
    case 'psiphon_error':
      return 'destructive'
    case 'test_fail':
    case 'test_rate_limited':
    case 'auto_disabled':
      return 'destructive'
    case 'assign':
    case 'psiphon_assign':
    case 'psiphon_rotate':
    case 'import':
    case 'auto_enabled':
    case 'test_ok':
      return 'secondary'
    default:
      return 'outline'
  }
}

function eventKindLabel(kind: string, t: (key: string) => string): string {
  switch (kind) {
    case 'assign':
      return t('Assignment')
    case 'psiphon_assign':
      return t('Psiphon assigned')
    case 'psiphon_rotate':
      return t('Psiphon rotated')
    case 'psiphon_rotate_429':
      return t('Psiphon 429 rotate')
    case 'psiphon_error':
      return t('Psiphon error')
    case 'import':
      return t('Imported')
    case 'clear':
      return t('Cleared')
    case 'unassign':
      return t('Unassigned')
    case 'cooldown_429':
      return t('429 cooldown')
    case 'switch_429':
      return t('429 switch')
    case 'test_fail':
      return t('Test failed')
    case 'test_rate_limited':
      return t('Rate limited (429)')
    case 'test_ok':
      return t('Test ok')
    case 'auto_disabled':
      return t('Auto-disabled')
    case 'auto_enabled':
      return t('Auto-enabled')
    default:
      return kind
  }
}
