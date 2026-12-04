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
  Check,
  Clock,
  Eye,
  Loader2,
  Network,
  Plus,
  RefreshCw,
  Search,
  ShieldAlert,
  ShieldBan,
  Trash2,
  X,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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
  UserGovernanceActionDialog,
  type GovernanceActionMode,
} from '@/features/users/components/user-governance-dialogs'
import { USER_STATUS } from '@/features/users/constants'
import { api } from '@/lib/api'
import { formatTimestamp } from '@/lib/format'
import { cn } from '@/lib/utils'

interface SuspiciousEventItem {
  id: number
  user_id: number
  username: string
  user_email?: string
  event_type: string
  severity: 'low' | 'medium' | 'high' | 'critical'
  risk_score?: number
  risk_factors?: string
  ip: string
  related_user_ids: string
  related_usernames: string
  details: string
  details_data?: string
  status: 'open' | 'reviewed' | 'dismissed'
  created_at: number
}

interface SuspiciousDetailsData {
  key: string
  args?: Record<string, unknown>
  signals?: Array<{ key: string; args?: Record<string, unknown> }>
}

interface SuspiciousSummary {
  open_count: number
  critical_count: number
  multi_account_ip_count: number
  banned_evasion_count: number
  pending_appeals_count?: number
}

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

export function SuspiciousEventsPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [tab, setTab] = useState<
    'events' | 'clusters' | 'banned_ips' | 'appeals'
  >('events')
  const [page, setPage] = useState(1)
  const [clusterPage, setClusterPage] = useState(1)
  const [bannedIPPage, setBannedIPPage] = useState(1)
  const [appealPage, setAppealPage] = useState(1)
  const [appealStatus, setAppealStatus] = useState('pending')
  const [search, setSearch] = useState('')
  const [eventType, setEventType] = useState('all')
  const [severity, setSeverity] = useState('all')
  const [status, setStatus] = useState('open')

  const [govTarget, setGovTarget] = useState<{
    userId: number
    username: string
    mode: GovernanceActionMode
  } | null>(null)

  const [banIPDialogOpen, setBanIPDialogOpen] = useState(false)
  const [banIPInput, setBanIPInput] = useState('')
  const [banIPReason, setBanIPReason] = useState('')

  const eventsQuery = useQuery({
    queryKey: [
      'admin-suspicious-events',
      page,
      search,
      eventType,
      severity,
      status,
    ],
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
      return (
        res.data?.data ?? {
          items: [],
          total: 0,
          page: 1,
          page_size: 20,
        }
      )
    },
    enabled: tab === 'banned_ips',
  })

  const updateStatusMutation = useMutation({
    mutationFn: async (payload: {
      id: number
      status: 'reviewed' | 'dismissed' | 'open'
    }) => {
      const res = await api.put(
        `/api/admin/suspicious_events/${payload.id}/status`,
        {
          status: payload.status,
        }
      )
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to update status')
      }
    },
    onSuccess: () => {
      toast.success(t('Event status updated'))
      void eventsQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to update status')
      )
    },
  })

  const banIPMutation = useMutation({
    mutationFn: async (payload: { ip: string; reason: string }) => {
      const res = await api.post('/api/admin/banned-ips', payload)
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to ban IP')
      }
    },
    onSuccess: () => {
      toast.success(t('IP address banned'))
      setBanIPDialogOpen(false)
      setBanIPInput('')
      setBanIPReason('')
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
      void eventsQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('Failed to ban IP'))
    },
  })

  const unbanIPMutation = useMutation({
    mutationFn: async (id: number) => {
      const res = await api.delete(`/api/admin/banned-ips/${id}`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to remove IP ban')
      }
    },
    onSuccess: () => {
      toast.success(t('IP ban removed'))
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to remove IP ban')
      )
    },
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

  const approveAppealMutation = useMutation({
    mutationFn: async (id: number) => {
      const res = await api.post(`/api/admin/banned-ips/appeals/${id}/approve`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to approve appeal')
      }
    },
    onSuccess: () => {
      toast.success(t('Appeal approved and IP unbanned'))
      void appealsQuery.refetch()
      void bannedIPsQuery.refetch()
      void clustersQuery.refetch()
      void eventsQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to approve appeal')
      )
    },
  })

  const rejectAppealMutation = useMutation({
    mutationFn: async (id: number) => {
      const res = await api.post(`/api/admin/banned-ips/appeals/${id}/reject`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || 'Failed to reject appeal')
      }
    },
    onSuccess: () => {
      toast.success(t('Appeal rejected'))
      void appealsQuery.refetch()
      void eventsQuery.refetch()
    },
    onError: (err: unknown) => {
      toast.error(
        err instanceof Error ? err.message : t('Failed to reject appeal')
      )
    },
  })

  const openBanIPModal = (presetIP = '') => {
    setBanIPInput(presetIP)
    setBanIPReason('')
    setBanIPDialogOpen(true)
  }

  const summary = eventsQuery.data?.summary ?? {
    open_count: 0,
    critical_count: 0,
    multi_account_ip_count: 0,
    banned_evasion_count: 0,
    pending_appeals_count: 0,
  }
  const events = eventsQuery.data?.items ?? []
  const totalEvents = eventsQuery.data?.total ?? 0
  const totalEventPages = Math.max(1, Math.ceil(totalEvents / 20))

  const clusters = clustersQuery.data?.items ?? []
  const totalClusters = clustersQuery.data?.total ?? 0
  const totalClusterPages = Math.max(1, Math.ceil(totalClusters / 15))

  const bannedIPs = bannedIPsQuery.data?.items ?? []
  const totalBannedIPs = bannedIPsQuery.data?.total ?? 0
  const totalBannedIPPages = Math.max(1, Math.ceil(totalBannedIPs / 20))

  const appeals = appealsQuery.data?.items ?? []
  const totalAppeals = appealsQuery.data?.total ?? 0
  const totalAppealPages = Math.max(1, Math.ceil(totalAppeals / 20))
  const pendingAppealsBadge =
    appealsQuery.data?.pending_count ?? summary.pending_appeals_count ?? 0

  const formatSuspiciousDetails = (ev: SuspiciousEventItem) => {
    if (!ev.details_data) return ev.details
    let payload: SuspiciousDetailsData | null = null
    try {
      payload = JSON.parse(ev.details_data) as SuspiciousDetailsData
    } catch {
      return ev.details
    }
    if (!payload?.key) return ev.details
    const args = payload.args ?? {}
    const num = (value: unknown) => Number(value ?? 0)

    let main = ''
    switch (payload.key) {
      case 'shared_ip':
        main = t(
          'Shared IP {{ip}} ({{count}} accounts, action={{action}}, risk={{risk}}/100)',
          {
            ip: args.ip ?? ev.ip,
            count: num(args.accounts),
            action: args.action ?? 'login',
            risk: num(args.risk),
          }
        )
        break
      case 'cross_ip_conversation':
        main = t(
          'Account {{username}} (#{{user_id}}) continued an identical conversation started by {{peer_username}} (#{{peer_id}})',
          {
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            peer_username: args.peer_username ?? '',
            peer_id: num(args.peer_id),
          }
        )
        break
      case 'banned_ip_registration':
        main = t(
          'Account registered from banned IP {{ip}} ({{reason}}) and was automatically suspended indefinitely.',
          { ip: args.ip ?? ev.ip, reason: args.reason ?? '' }
        )
        break
      case 'referral_farming':
        main = t(
          'Suspected referral farming between {{username}} (#{{user_id}}) and inviter {{inviter_username}} (#{{inviter_id}})',
          {
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            inviter_username: args.inviter_username ?? '',
            inviter_id: num(args.inviter_id),
          }
        )
        break
      case 'subnet_registration_burst':
        main = t(
          '{{count}} accounts registered from subnet {{subnet}}* within 24h (latest: {{username}} #{{user_id}})',
          {
            count: num(args.count),
            subnet: args.subnet ?? '',
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
          }
        )
        break
      case 'credential_stuffing':
        main = t(
          'IP {{ip}} had {{attempts}} failed login attempts across {{distinct}} distinct username(s) in 15 minutes',
          {
            ip: args.ip ?? ev.ip,
            attempts: num(args.attempts),
            distinct: num(args.distinct),
          }
        )
        break
      case 'token_multi_subnet_sharing':
        main = t(
          'API token #{{token_id}} for {{username}} (#{{user_id}}) was used from {{count}} distinct /24 subnets within 30 minutes (possible key leak or resale)',
          {
            token_id: num(args.token_id),
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            count: num(args.subnet_count),
          }
        )
        break
      case 'rapid_subnet_hopping':
        main = t(
          'Account {{username}} (#{{user_id}}) rotated across {{count}} distinct /24 subnets within 15 minutes (possible proxy farm or account sharing)',
          {
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            count: num(args.subnet_count),
          }
        )
        break
      case 'redemption_bruteforce':
        main = t(
          'Account {{username}} (#{{user_id}}) submitted {{count}} invalid redemption codes from IP {{ip}} within 15 minutes',
          {
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            count: num(args.count),
            ip: args.ip ?? ev.ip,
          }
        )
        break
      case 'client_error_burst':
        main = t(
          'Account {{username}} (#{{user_id}}) generated {{count}} HTTP 4xx/429 errors from IP {{ip}} in 5 minutes (possible scraping or automated probing)',
          {
            username: args.username ?? ev.username,
            user_id: num(args.user_id) || ev.user_id,
            count: num(args.count),
            ip: args.ip ?? ev.ip,
          }
        )
        break
      default:
        return ev.details
    }

    const signalLabel = (signal: {
      key: string
      args?: Record<string, unknown>
    }) => {
      const signalArgs = signal.args ?? {}
      switch (signal.key) {
        case 'banned_ip':
          return t('The IP is on the banned IP list')
        case 'restricted_peers':
          return t('Shares the IP with restricted account(s): {{names}}', {
            names: Array.isArray(signalArgs.names)
              ? (signalArgs.names as string[]).join(', ')
              : '',
          })
        case 'quota_exhausted_peers':
          return t('Active right after quota-exhausted peer(s): {{names}}', {
            names: Array.isArray(signalArgs.names)
              ? (signalArgs.names as string[]).join(', ')
              : '',
          })
        case 'same_ip_referral':
        case 'same_ip_referral_loop':
          return t('Inviter and invitee share the same IP')
        case 'similar_prompt_pattern':
          return t(
            'Identical or similar prompts detected across accounts on this IP'
          )
        case 'model_handoff_pattern':
          return t(
            'Continued using the same model immediately after a peer exhausted its quota'
          )
        case 'identical_user_agent':
          return t('Identical browser/client User-Agent')
        case 'high_account_density':
          return t('{{count}} accounts on the same IP', {
            count: Number(signalArgs.count ?? 0),
          })
        case 'rapid_signup_24h':
          return t('{{count}} registrations from this IP in 24h', {
            count: Number(signalArgs.count ?? 0),
          })
        case 'cross_ip_handoff':
          return t('The conversation moved to a different IP address')
        case 'post_rate_limit_continuation':
          return t(
            'The previous account hit a rate limit shortly before this request'
          )
        case 'post_quota_exhaustion_continuation':
          return t('The previous account had exhausted its quota')
        case 'multi_turn_thread_match':
          return t('A multi-turn thread matched exactly')
        case 'self_referral_same_ip':
          return t('The inviter used the exact same IP address')
        case 'self_referral_same_subnet':
          return t('The inviter shares the same /24 subnet')
        case 'self_referral_same_inbox':
          return t('The inviter shares the same canonical email inbox')
        default:
          return ''
      }
    }

    const signals = (payload.signals ?? [])
      .map(signalLabel)
      .filter((label) => label !== '')
    return signals.length > 0
      ? `${main} | ${t('Signals')}: ${signals.join('; ')}`
      : main
  }

  const eventTypeLabel = (typ: string) => {
    switch (typ) {
      case 'banned_ip_evasion':
        return t('Banned IP Evasion')
      case 'cross_ip_conversation_hopping':
        return t('Cross-IP Conversation Hopping')
      case 'multi_account_ip':
        return t('Multi-Account Shared IP')
      case 'rapid_signup_ip':
        return t('Rapid Multi-Signup')
      case 'quota_exhaustion_hopping':
        return t('Quota-Exhaustion Account Hopping')
      case 'similar_prompt_pattern':
        return t('Repeated Prompt Pattern')
      case 'violation_burst':
        return t('Policy Violation Burst')
      case 'referral_abuse':
        return t('Referral / Invite Farming')
      case 'credential_stuffing':
        return t('Credential Stuffing / Brute Force')
      case 'token_ip_sharing':
        return t('API Key Multi-IP Sharing')
      case 'rapid_ip_hopping':
        return t('Rapid Multi-Subnet Hopping')
      case 'redemption_abuse':
        return t('Redemption Code Brute Force')
      case 'error_burst_probing':
        return t('High-Frequency Error Probing')
      default:
        return typ
    }
  }

  const getRiskRowClass = (sev: string) => {
    switch (sev) {
      case 'critical':
      case 'high':
        return 'bg-red-50/75 hover:bg-red-100/60 dark:bg-red-950/25 dark:hover:bg-red-950/40'
      case 'medium':
        return 'bg-amber-50/75 hover:bg-amber-100/60 dark:bg-amber-950/20 dark:hover:bg-amber-950/35'
      default:
        return 'bg-background'
    }
  }

  const severityBadge = (sev: string, score?: number) => {
    const scoreSuffix = score && score > 0 ? ` (${score})` : ''
    switch (sev) {
      case 'critical':
        return (
          <Badge
            variant='destructive'
            className='bg-red-600 whitespace-nowrap text-white'
          >
            {t('Critical')}
            {scoreSuffix}
          </Badge>
        )
      case 'high':
        return (
          <Badge
            variant='outline'
            className='border-red-500/50 bg-red-500/10 whitespace-nowrap text-red-700 dark:text-red-400'
          >
            {t('High')}
            {scoreSuffix}
          </Badge>
        )
      case 'medium':
        return (
          <Badge
            variant='outline'
            className='border-amber-500/50 bg-amber-500/10 whitespace-nowrap text-amber-800 dark:text-amber-300'
          >
            {t('Medium')}
            {scoreSuffix}
          </Badge>
        )
      default:
        return (
          <Badge variant='secondary' className='whitespace-nowrap'>
            {t('Low')}
            {scoreSuffix}
          </Badge>
        )
    }
  }

  const accountStatusBadge = (st: number) => {
    if (st === USER_STATUS.BANNED) {
      return (
        <Badge variant='destructive' className='text-[10px]'>
          {t('Banned')}
        </Badge>
      )
    }
    if (st === USER_STATUS.SUSPENDED) {
      return (
        <Badge variant='outline' className='text-[10px]'>
          {t('Suspended')}
        </Badge>
      )
    }
    if (st === USER_STATUS.ENABLED) {
      return (
        <Badge variant='secondary' className='text-[10px]'>
          {t('Active')}
        </Badge>
      )
    }
    return (
      <Badge variant='secondary' className='text-[10px]'>
        {t('Disabled')}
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
            <Button
              size='sm'
              variant='outline'
              onClick={() => openBanIPModal('')}
            >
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
            <Button
              size='sm'
              variant='outline'
              onClick={() => {
                void eventsQuery.refetch()
                if (tab === 'clusters') void clustersQuery.refetch()
                if (tab === 'banned_ips') void bannedIPsQuery.refetch()
                if (tab === 'appeals') void appealsQuery.refetch()
              }}
            >
              <RefreshCw className='mr-1.5 h-4 w-4' />
              {t('Refresh')}
            </Button>
          </div>
        </SectionPageLayout.Actions>

        <SectionPageLayout.Content>
          <div className='space-y-4'>
            {/* Summary KPI Strip */}
            <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <ShieldAlert className='text-foreground h-3.5 w-3.5' />
                    {t('Open Alerts')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {summary.open_count}
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <Ban className='text-foreground h-3.5 w-3.5' />
                    {t('High / Critical Alerts')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {summary.critical_count}
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <AlertTriangle className='text-foreground h-3.5 w-3.5' />
                    {t('Banned IP Evasions')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {summary.banned_evasion_count}
                </CardContent>
              </Card>
              <Card>
                <CardHeader className='pb-1.5'>
                  <CardTitle className='text-muted-foreground flex items-center gap-1.5 text-xs font-medium'>
                    <Network className='text-foreground h-3.5 w-3.5' />
                    {t('Linked Account Clusters')}
                  </CardTitle>
                </CardHeader>
                <CardContent className='text-2xl font-bold tabular-nums'>
                  {summary.multi_account_ip_count}
                </CardContent>
              </Card>
            </div>

            <Tabs
              value={tab}
              onValueChange={(v) =>
                setTab(v as 'events' | 'clusters' | 'banned_ips' | 'appeals')
              }
              className='space-y-4'
            >
              <div className='flex flex-wrap items-center justify-between gap-3'>
                <TabsList className='grid h-auto w-full grid-cols-2 gap-1 sm:inline-flex sm:h-8 sm:w-fit'>
                  <TabsTrigger
                    value='events'
                    className='h-auto py-1.5 text-[11px] leading-tight whitespace-normal sm:text-xs'
                  >
                    {t('Security Events')} ({summary.open_count})
                  </TabsTrigger>
                  <TabsTrigger
                    value='clusters'
                    className='h-auto py-1.5 text-[11px] leading-tight whitespace-normal sm:text-xs'
                  >
                    {t('Multi-Account IP Clusters')} (
                    {summary.multi_account_ip_count})
                  </TabsTrigger>
                  <TabsTrigger
                    value='banned_ips'
                    className='h-auto py-1.5 text-[11px] leading-tight whitespace-normal sm:text-xs'
                  >
                    {t('Banned IPs')}
                  </TabsTrigger>
                  <TabsTrigger
                    value='appeals'
                    className='h-auto py-1.5 text-[11px] leading-tight whitespace-normal sm:text-xs'
                  >
                    {t('IP Appeals')}
                    {pendingAppealsBadge > 0 ? ` (${pendingAppealsBadge})` : ''}
                  </TabsTrigger>
                </TabsList>

                <div className='relative w-full sm:w-72'>
                  <Search className='text-muted-foreground pointer-events-none absolute top-2.5 left-2.5 h-4 w-4' />
                  <Input
                    placeholder={t('Search username, email, IP...')}
                    className='h-9 pl-8 text-xs'
                    value={search}
                    onChange={(e) => {
                      setSearch(e.target.value)
                      setPage(1)
                      setClusterPage(1)
                      setBannedIPPage(1)
                      setAppealPage(1)
                    }}
                  />
                </div>
              </div>

              <TabsContent value='events' className='space-y-4'>
                {/* Filters */}
                <div className='flex flex-wrap items-center gap-2'>
                  <Select
                    value={status}
                    onValueChange={(v) => {
                      setStatus(v ?? 'open')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger className='h-8 w-36 text-xs'>
                      <SelectValue placeholder={t('Status')} />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value='open'>{t('Open')}</SelectItem>
                      <SelectItem value='reviewed'>{t('Reviewed')}</SelectItem>
                      <SelectItem value='dismissed'>
                        {t('Dismissed')}
                      </SelectItem>
                      <SelectItem value='all'>{t('All Statuses')}</SelectItem>
                    </SelectContent>
                  </Select>

                  <Select
                    value={severity}
                    onValueChange={(v) => {
                      setSeverity(v ?? 'all')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger className='h-8 w-36 text-xs'>
                      <SelectValue placeholder={t('Severity')} />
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
                    value={eventType}
                    onValueChange={(v) => {
                      setEventType(v ?? 'all')
                      setPage(1)
                    }}
                  >
                    <SelectTrigger className='h-8 w-56 text-xs'>
                      <SelectValue placeholder={t('Event Type')}>
                        {eventType === 'all'
                          ? t('All Event Types')
                          : eventTypeLabel(eventType)}
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value='all'>
                        {t('All Event Types')}
                      </SelectItem>
                      <SelectItem value='banned_ip_evasion'>
                        {t('Banned IP Evasion')}
                      </SelectItem>
                      <SelectItem value='cross_ip_conversation_hopping'>
                        {t('Cross-IP Conversation Hopping')}
                      </SelectItem>
                      <SelectItem value='quota_exhaustion_hopping'>
                        {t('Quota-Exhaustion Account Hopping')}
                      </SelectItem>
                      <SelectItem value='similar_prompt_pattern'>
                        {t('Repeated Prompt Pattern')}
                      </SelectItem>
                      <SelectItem value='multi_account_ip'>
                        {t('Multi-Account Shared IP')}
                      </SelectItem>
                      <SelectItem value='rapid_signup_ip'>
                        {t('Rapid Multi-Signup')}
                      </SelectItem>
                      <SelectItem value='referral_abuse'>
                        {t('Referral / Invite Farming')}
                      </SelectItem>
                      <SelectItem value='credential_stuffing'>
                        {t('Credential Stuffing / Brute Force')}
                      </SelectItem>
                      <SelectItem value='token_ip_sharing'>
                        {t('API Key Multi-IP Sharing')}
                      </SelectItem>
                      <SelectItem value='rapid_ip_hopping'>
                        {t('Rapid Multi-Subnet Hopping')}
                      </SelectItem>
                      <SelectItem value='redemption_abuse'>
                        {t('Redemption Code Brute Force')}
                      </SelectItem>
                      <SelectItem value='error_burst_probing'>
                        {t('High-Frequency Error Probing')}
                      </SelectItem>
                      <SelectItem value='violation_burst'>
                        {t('Policy Violation Burst')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <Card>
                  <CardContent className='pt-4'>
                    <div className='overflow-x-auto'>
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>{t('Time')}</TableHead>
                            <TableHead>{t('Risk')}</TableHead>
                            <TableHead>{t('Event')}</TableHead>
                            <TableHead>{t('User')}</TableHead>
                            <TableHead>{t('IP Address')}</TableHead>
                            <TableHead className='min-w-[260px]'>
                              {t('Details & Linked Accounts')}
                            </TableHead>
                            <TableHead className='min-w-[250px] text-right'>
                              {t('Actions')}
                            </TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {eventsQuery.isLoading && (
                            <TableRow>
                              <TableCell
                                colSpan={7}
                                className='py-8 text-center'
                              >
                                <Loader2 className='text-muted-foreground mx-auto h-5 w-5 animate-spin' />
                              </TableCell>
                            </TableRow>
                          )}
                          {!eventsQuery.isLoading && events.length === 0 && (
                            <TableRow>
                              <TableCell
                                colSpan={7}
                                className='text-muted-foreground py-8 text-center text-sm'
                              >
                                {t(
                                  'No suspicious events matching the selected filters.'
                                )}
                              </TableCell>
                            </TableRow>
                          )}
                          {!eventsQuery.isLoading &&
                            events.length > 0 &&
                            events.map((ev) => (
                              <TableRow
                                key={ev.id}
                                className={getRiskRowClass(ev.severity)}
                              >
                                <TableCell className='align-top text-xs whitespace-nowrap'>
                                  {formatTimestamp(ev.created_at)}
                                </TableCell>
                                <TableCell className='align-top'>
                                  {severityBadge(ev.severity, ev.risk_score)}
                                </TableCell>
                                <TableCell className='align-top text-xs font-medium whitespace-nowrap'>
                                  {eventTypeLabel(ev.event_type)}
                                </TableCell>
                                <TableCell className='align-top text-xs'>
                                  <button
                                    type='button'
                                    className='text-primary block text-left font-mono font-medium hover:underline'
                                    onClick={() =>
                                      void navigate({
                                        to: '/users/$id',
                                        params: { id: String(ev.user_id) },
                                      })
                                    }
                                  >
                                    {ev.username} (#{ev.user_id})
                                  </button>
                                  {ev.user_email && (
                                    <div className='text-muted-foreground mt-0.5 text-[11px] break-all'>
                                      {ev.user_email}
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell className='align-top font-mono text-xs whitespace-nowrap'>
                                  {ev.ip || '-'}
                                </TableCell>
                                <TableCell className='max-w-md align-top text-xs break-words whitespace-normal'>
                                  <div className='leading-snug'>
                                    {formatSuspiciousDetails(ev)}
                                  </div>
                                  {ev.related_usernames && (
                                    <div className='text-muted-foreground mt-1 text-[11px]'>
                                      {t('Linked')}: {ev.related_usernames}
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell className='text-right align-top whitespace-normal'>
                                  <div className='grid grid-cols-3 justify-items-end gap-1 sm:flex sm:flex-wrap sm:items-center sm:justify-end'>
                                    <Button
                                      type='button'
                                      variant='outline'
                                      size='sm'
                                      className='text-foreground h-7 px-2 text-[11px]'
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
                                      type='button'
                                      variant='outline'
                                      size='sm'
                                      className='text-foreground h-7 px-2 text-[11px]'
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
                                      type='button'
                                      variant='outline'
                                      size='sm'
                                      className='text-foreground h-7 px-2 text-[11px]'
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
                                      type='button'
                                      variant='outline'
                                      size='sm'
                                      className='text-foreground h-7 px-2 text-[11px]'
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
                                    {ev.ip && (
                                      <Button
                                        type='button'
                                        variant='outline'
                                        size='sm'
                                        className='text-foreground h-7 px-2 text-[11px]'
                                        title={t('Ban IP')}
                                        onClick={() => openBanIPModal(ev.ip)}
                                      >
                                        <ShieldBan className='h-3.5 w-3.5' />
                                      </Button>
                                    )}
                                    {ev.status === 'open' && (
                                      <>
                                        <Button
                                          type='button'
                                          variant='outline'
                                          size='sm'
                                          className='text-foreground h-7 px-2 text-[11px]'
                                          disabled={
                                            updateStatusMutation.isPending
                                          }
                                          onClick={() =>
                                            updateStatusMutation.mutate({
                                              id: ev.id,
                                              status: 'reviewed',
                                            })
                                          }
                                        >
                                          <Check className='mr-1 h-3 w-3' />
                                          {t('Review')}
                                        </Button>
                                        <Button
                                          type='button'
                                          variant='outline'
                                          size='sm'
                                          className='text-foreground h-7 px-2 text-[11px]'
                                          disabled={
                                            updateStatusMutation.isPending
                                          }
                                          onClick={() =>
                                            updateStatusMutation.mutate({
                                              id: ev.id,
                                              status: 'dismissed',
                                            })
                                          }
                                        >
                                          <X className='mr-1 h-3 w-3' />
                                          {t('Dismiss')}
                                        </Button>
                                      </>
                                    )}
                                  </div>
                                </TableCell>
                              </TableRow>
                            ))}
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
                          onClick={() =>
                            setPage((p) => Math.min(totalEventPages, p + 1))
                          }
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
                      {t(
                        'Linked Multi-Account Clusters (Merged Across Shared IPs)'
                      )}
                    </CardTitle>
                  </CardHeader>
                  <CardContent>
                    {clustersQuery.isLoading && (
                      <div className='flex justify-center py-8'>
                        <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                      </div>
                    )}
                    {!clustersQuery.isLoading && clusters.length === 0 && (
                      <p className='text-muted-foreground py-8 text-center text-sm'>
                        {t('No shared multi-account IP clusters detected yet.')}
                      </p>
                    )}
                    {!clustersQuery.isLoading && clusters.length > 0 && (
                      <div className='space-y-3'>
                        {clusters.map((cluster) => {
                          const clusterIPs =
                            cluster.ips && cluster.ips.length > 0
                              ? cluster.ips
                              : [
                                  {
                                    ip: cluster.ip,
                                    is_ip_banned: Boolean(cluster.is_ip_banned),
                                    account_count: cluster.account_count,
                                    last_seen_at: cluster.last_seen_at,
                                  },
                                ]
                          return (
                            <div
                              key={cluster.cluster_id || cluster.ip}
                              className={cn(
                                'space-y-3 rounded-lg border p-3.5',
                                cluster.has_banned || cluster.is_ip_banned
                                  ? 'border-red-300 bg-red-50/50 dark:border-red-900 dark:bg-red-950/20'
                                  : 'bg-muted/20'
                              )}
                            >
                              <div className='flex flex-wrap items-center justify-between gap-2'>
                                <div className='flex flex-wrap items-center gap-1.5'>
                                  <Badge
                                    variant='secondary'
                                    className='font-semibold'
                                  >
                                    {t('{{count}} accounts', {
                                      count: cluster.account_count,
                                    })}
                                  </Badge>
                                  <Badge variant='outline'>
                                    {t('{{count}} shared IPs', {
                                      count: clusterIPs.length,
                                    })}
                                  </Badge>
                                  {cluster.has_banned && (
                                    <Badge
                                      variant='outline'
                                      className='border-red-500/40 text-red-700 dark:text-red-400'
                                    >
                                      {t('Includes Banned / Suspended')}
                                    </Badge>
                                  )}
                                </div>
                                <span className='text-muted-foreground text-xs'>
                                  {t('Last seen')}:{' '}
                                  {formatTimestamp(cluster.last_seen_at)}
                                </span>
                              </div>

                              {/* All merged IP chips with per-IP Ban action */}
                              <div className='flex flex-wrap items-center gap-1.5'>
                                {clusterIPs.map((ipEntry) => (
                                  <div
                                    key={ipEntry.ip}
                                    className='bg-background inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-md border px-2 py-1 text-xs'
                                  >
                                    <span className='min-w-0 font-mono font-medium break-all'>
                                      {ipEntry.ip}
                                    </span>
                                    {ipEntry.is_ip_banned ? (
                                      <Badge
                                        variant='destructive'
                                        className='h-4 bg-red-600 px-1.5 text-[10px] text-white'
                                      >
                                        {t('IP Banned')}
                                      </Badge>
                                    ) : (
                                      <button
                                        type='button'
                                        className='text-muted-foreground hover:text-destructive inline-flex items-center gap-0.5 text-[11px] font-medium transition-colors'
                                        onClick={() =>
                                          openBanIPModal(ipEntry.ip)
                                        }
                                        title={t('Ban IP')}
                                      >
                                        <ShieldBan className='h-3 w-3' />
                                        {t('Ban IP')}
                                      </button>
                                    )}
                                  </div>
                                ))}
                              </div>

                              {/* Deduplicated Accounts Grid */}
                              <div className='grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                                {cluster.accounts.map((acc) => (
                                  <div
                                    key={`${cluster.cluster_id || cluster.ip}-${acc.user_id}`}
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
                                      {acc.email && (
                                        <div className='text-muted-foreground truncate text-[10px]'>
                                          {acc.email}
                                        </div>
                                      )}
                                      <div className='text-muted-foreground text-[10px]'>
                                        {t('Seen {{count}}x', {
                                          count: acc.seen_count,
                                        })}
                                        {acc.ips && acc.ips.length > 0 && (
                                          <span className='ml-1.5 font-mono break-all'>
                                            · {acc.ips.join(', ')}
                                          </span>
                                        )}
                                      </div>
                                    </div>
                                    <div className='flex shrink-0 items-center gap-0.5'>
                                      {accountStatusBadge(acc.status)}
                                      <Button
                                        type='button'
                                        variant='ghost'
                                        size='icon'
                                        className='text-foreground h-6 w-6'
                                        title={t('Send Warning')}
                                        onClick={() =>
                                          setGovTarget({
                                            userId: acc.user_id,
                                            username: acc.username,
                                            mode: 'warn',
                                          })
                                        }
                                      >
                                        <AlertTriangle className='h-3 w-3' />
                                      </Button>
                                      <Button
                                        type='button'
                                        variant='ghost'
                                        size='icon'
                                        className='text-foreground h-6 w-6'
                                        title={t('Suspend User')}
                                        onClick={() =>
                                          setGovTarget({
                                            userId: acc.user_id,
                                            username: acc.username,
                                            mode: 'suspend',
                                          })
                                        }
                                      >
                                        <Clock className='h-3 w-3' />
                                      </Button>
                                      <Button
                                        type='button'
                                        variant='ghost'
                                        size='icon'
                                        className='text-foreground h-6 w-6'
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
                          )
                        })}
                      </div>
                    )}

                    <div className='mt-4 flex items-center justify-between text-xs'>
                      <span className='text-muted-foreground'>
                        {t(
                          'Page {{page}} of {{total}} ({{count}} IP clusters)',
                          {
                            page: clusterPage,
                            total: totalClusterPages,
                            count: totalClusters,
                          }
                        )}
                      </span>
                      <div className='flex items-center gap-2'>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={clusterPage <= 1}
                          onClick={() =>
                            setClusterPage((p) => Math.max(1, p - 1))
                          }
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={clusterPage >= totalClusterPages}
                          onClick={() =>
                            setClusterPage((p) =>
                              Math.min(totalClusterPages, p + 1)
                            )
                          }
                        >
                          {t('Next')}
                        </Button>
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              <TabsContent value='banned_ips' className='space-y-4'>
                <Card>
                  <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-3'>
                    <CardTitle className='text-sm font-semibold'>
                      {t('Banned IP Addresses')}
                    </CardTitle>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => openBanIPModal('')}
                    >
                      <Plus className='mr-1 h-3.5 w-3.5' />
                      {t('Add Banned IP')}
                    </Button>
                  </CardHeader>
                  <CardContent>
                    <p className='text-muted-foreground mb-3 text-xs'>
                      {t(
                        'Banned IPs are immediately blocked from the entire site with a 403 Forbidden page displaying the ban reason and a once-daily appeal form.'
                      )}
                    </p>
                    {bannedIPsQuery.isLoading && (
                      <div className='flex justify-center py-8'>
                        <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                      </div>
                    )}
                    {!bannedIPsQuery.isLoading && bannedIPs.length === 0 && (
                      <p className='text-muted-foreground py-8 text-center text-sm'>
                        {t('No banned IP addresses yet.')}
                      </p>
                    )}
                    {!bannedIPsQuery.isLoading && bannedIPs.length > 0 && (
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
                            {bannedIPs.map((item) => (
                              <TableRow key={item.id}>
                                <TableCell className='font-mono text-xs font-medium'>
                                  {item.ip}
                                </TableCell>
                                <TableCell className='max-w-md text-xs break-words whitespace-normal'>
                                  {item.reason}
                                </TableCell>
                                <TableCell className='text-xs'>
                                  {item.banned_by_name || `#${item.banned_by}`}
                                </TableCell>
                                <TableCell className='text-xs whitespace-nowrap'>
                                  {formatTimestamp(item.created_at)}
                                </TableCell>
                                <TableCell className='text-right'>
                                  <Button
                                    type='button'
                                    variant='outline'
                                    size='sm'
                                    className='text-foreground h-7 px-2 text-xs'
                                    disabled={unbanIPMutation.isPending}
                                    onClick={() =>
                                      unbanIPMutation.mutate(item.id)
                                    }
                                  >
                                    <Trash2 className='mr-1 h-3 w-3' />
                                    {t('Unban IP')}
                                  </Button>
                                </TableCell>
                              </TableRow>
                            ))}
                          </TableBody>
                        </Table>
                      </div>
                    )}

                    <div className='mt-4 flex items-center justify-between text-xs'>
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
                          onClick={() =>
                            setBannedIPPage((p) => Math.max(1, p - 1))
                          }
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={bannedIPPage >= totalBannedIPPages}
                          onClick={() =>
                            setBannedIPPage((p) =>
                              Math.min(totalBannedIPPages, p + 1)
                            )
                          }
                        >
                          {t('Next')}
                        </Button>
                      </div>
                    </div>
                  </CardContent>
                </Card>
              </TabsContent>

              <TabsContent value='appeals' className='space-y-4'>
                <div className='flex items-center gap-2'>
                  <Select
                    value={appealStatus}
                    onValueChange={(v) => {
                      setAppealStatus(v ?? 'pending')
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
                  <CardHeader className='pb-3'>
                    <CardTitle className='text-sm font-semibold'>
                      {t('Banned IP Appeals')}
                    </CardTitle>
                  </CardHeader>
                  <CardContent>
                    {appealsQuery.isLoading && (
                      <div className='flex justify-center py-8'>
                        <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                      </div>
                    )}
                    {!appealsQuery.isLoading && appeals.length === 0 && (
                      <p className='text-muted-foreground py-8 text-center text-sm'>
                        {t('No IP ban appeals found.')}
                      </p>
                    )}
                    {!appealsQuery.isLoading && appeals.length > 0 && (
                      <div className='overflow-x-auto'>
                        <Table>
                          <TableHeader>
                            <TableRow>
                              <TableHead>{t('Time')}</TableHead>
                              <TableHead>{t('IP Address')}</TableHead>
                              <TableHead>{t('Email')}</TableHead>
                              <TableHead className='min-w-[240px]'>
                                {t('Appeal Message')}
                              </TableHead>
                              <TableHead>{t('Status')}</TableHead>
                              <TableHead className='text-right'>
                                {t('Actions')}
                              </TableHead>
                            </TableRow>
                          </TableHeader>
                          <TableBody>
                            {appeals.map((ap) => {
                              let appealBadgeVariant:
                                | 'secondary'
                                | 'destructive'
                                | 'outline' = 'outline'
                              let appealStatusLabel = t('Pending')
                              if (ap.status === 'approved') {
                                appealBadgeVariant = 'secondary'
                                appealStatusLabel = t('Approved')
                              } else if (ap.status === 'rejected') {
                                appealBadgeVariant = 'destructive'
                                appealStatusLabel = t('Rejected')
                              }
                              return (
                                <TableRow key={ap.id}>
                                  <TableCell className='align-top text-xs whitespace-nowrap'>
                                    {formatTimestamp(ap.created_at)}
                                  </TableCell>
                                  <TableCell className='align-top font-mono text-xs font-medium whitespace-nowrap'>
                                    <div>{ap.ip}</div>
                                    {ap.ban_reason && (
                                      <div
                                        className='text-muted-foreground mt-0.5 max-w-[180px] truncate text-[10px]'
                                        title={ap.ban_reason}
                                      >
                                        {ap.ban_reason}
                                      </div>
                                    )}
                                  </TableCell>
                                  <TableCell className='align-top text-xs break-all'>
                                    {ap.email}
                                  </TableCell>
                                  <TableCell className='max-w-md align-top text-xs break-words whitespace-pre-wrap'>
                                    {ap.message}
                                  </TableCell>
                                  <TableCell className='align-top'>
                                    <Badge
                                      variant={appealBadgeVariant}
                                      className='text-[11px]'
                                    >
                                      {appealStatusLabel}
                                    </Badge>
                                  </TableCell>
                                  <TableCell className='text-right align-top whitespace-nowrap'>
                                    {ap.status === 'pending' ? (
                                      <div className='flex items-center justify-end gap-1.5'>
                                        <Button
                                          type='button'
                                          size='sm'
                                          variant='outline'
                                          className='h-7 border-emerald-500/40 px-2 text-xs text-emerald-700 hover:bg-emerald-500/10 dark:text-emerald-400'
                                          disabled={
                                            approveAppealMutation.isPending
                                          }
                                          onClick={() =>
                                            approveAppealMutation.mutate(ap.id)
                                          }
                                        >
                                          <Check className='mr-1 h-3 w-3' />
                                          {t('Approve & Unban')}
                                        </Button>
                                        <Button
                                          type='button'
                                          size='sm'
                                          variant='outline'
                                          className='text-destructive h-7 px-2 text-xs'
                                          disabled={
                                            rejectAppealMutation.isPending
                                          }
                                          onClick={() =>
                                            rejectAppealMutation.mutate(ap.id)
                                          }
                                        >
                                          <X className='mr-1 h-3 w-3' />
                                          {t('Reject')}
                                        </Button>
                                      </div>
                                    ) : (
                                      <span className='text-muted-foreground text-xs'>
                                        {ap.reviewed_by_name || '-'}
                                      </span>
                                    )}
                                  </TableCell>
                                </TableRow>
                              )
                            })}
                          </TableBody>
                        </Table>
                      </div>
                    )}

                    <div className='mt-4 flex items-center justify-between text-xs'>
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
                          onClick={() =>
                            setAppealPage((p) => Math.max(1, p - 1))
                          }
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={appealPage >= totalAppealPages}
                          onClick={() =>
                            setAppealPage((p) =>
                              Math.min(totalAppealPages, p + 1)
                            )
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
      </SectionPageLayout>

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

      {/* Ban IP Dialog */}
      <Dialog open={banIPDialogOpen} onOpenChange={setBanIPDialogOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <ShieldBan className='h-4 w-4' />
              {t('Ban IP Address')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'This IP will be immediately blocked across the entire site with a 403 page displaying your reason and a daily appeal form.'
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3 py-2'>
            <div className='space-y-1.5'>
              <Label>{t('IP Address')} *</Label>
              <Input
                placeholder='203.0.113.10'
                value={banIPInput}
                onChange={(e) => setBanIPInput(e.target.value)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>{t('Reason')} *</Label>
              <Textarea
                rows={3}
                placeholder={t('Describe why this IP is banned...')}
                value={banIPReason}
                onChange={(e) => setBanIPReason(e.target.value)}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setBanIPDialogOpen(false)}>
              {t('Cancel')}
            </Button>
            <Button
              disabled={
                banIPMutation.isPending ||
                !banIPInput.trim() ||
                !banIPReason.trim()
              }
              onClick={() =>
                banIPMutation.mutate({
                  ip: banIPInput.trim(),
                  reason: banIPReason.trim(),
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
    </>
  )
}
