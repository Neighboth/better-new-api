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
import { useNavigate, useParams } from '@tanstack/react-router'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  BadgeCheck,
  Ban,
  Calendar,
  CheckCircle2,
  Clock,
  Coins,
  CreditCard,
  Download,
  Gift,
  Globe,
  Headphones,
  Link2,
  Mail,
  MonitorSmartphone,
  RefreshCw,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
  Trash2,
  UserCircle2,
  Wallet,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { GroupRateLimitCard } from '@/components/group-rate-limit-card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { IconBadge, type IconBadgeTone } from '@/components/ui/icon-badge'
import { Progress } from '@/components/ui/progress'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TitledCard } from '@/components/ui/titled-card'
import { MailDialog } from '@/features/users/components/mail-dialog'
import {
  UserGovernanceActionDialog,
  type GovernanceActionMode,
} from '@/features/users/components/user-governance-dialogs'
import { USER_ROLE, USER_ROLES, USER_STATUS } from '@/features/users/constants'
import {
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import { getUserAvatarStyle } from '@/lib/avatar'
import { formatCurrencyFromUSD } from '@/lib/currency'
import {
  formatQuota,
  formatTimestamp,
  formatTimestampRelative,
} from '@/lib/format'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  getUserDetail,
  type UserDetailFineTuningJob,
  type UserDetailPayload,
  type UserDetailResponse,
  type UserDetailWarning,
} from './api'
import { UserApiKeysCard } from './components/user-api-keys-card'
import { UserArchiveDownload } from './components/user-archive-download'
import { UserUsageLogsCard } from './components/user-usage-logs-card'

function DetailRow(props: {
  label: string
  value: React.ReactNode
  mono?: boolean
}) {
  return (
    <div className='grid grid-cols-[140px_minmax(0,1fr)] items-baseline gap-3 py-2.5 text-sm'>
      <dt className='text-muted-foreground text-xs font-medium'>
        {props.label}
      </dt>
      <dd
        className={cn(
          'min-w-0 break-words font-medium',
          props.mono && 'font-mono text-xs'
        )}
      >
        {props.value}
      </dd>
    </div>
  )
}

function MetricCard(props: {
  icon: React.ReactNode
  tone: IconBadgeTone
  accentBorder: string
  label: string
  value: React.ReactNode
  subtitle?: React.ReactNode
}) {
  return (
    <div
      className={cn(
        'bg-card flex flex-col justify-between gap-2.5 rounded-2xl border p-4 shadow-xs transition-colors',
        props.accentBorder
      )}
    >
      <div className='flex items-center justify-between gap-2'>
        <span className='text-muted-foreground text-xs font-medium'>
          {props.label}
        </span>
        <IconBadge tone={props.tone} size='sm'>
          {props.icon}
        </IconBadge>
      </div>
      <div className='space-y-0.5'>
        <div className='text-xl leading-tight font-bold tracking-tight tabular-nums'>
          {props.value}
        </div>
        {props.subtitle && (
          <div className='text-muted-foreground truncate text-[11px] tabular-nums'>
            {props.subtitle}
          </div>
        )}
      </div>
    </div>
  )
}

export function UserDetail() {
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.auth.user)
  const navigate = useNavigate()
  const { id: rawId } = useParams({ from: '/_authenticated/users/$id' })
  const userId = Number(rawId)
  const [ftLogTarget, setFtLogTarget] =
    useState<UserDetailFineTuningJob | null>(null)
  const [ftDeleteTarget, setFtDeleteTarget] =
    useState<UserDetailFineTuningJob | null>(null)
  const [govMode, setGovMode] = useState<GovernanceActionMode>(null)
  const [warningToDelete, setWarningToDelete] =
    useState<UserDetailWarning | null>(null)
  const [hardDeleteOpen, setHardDeleteOpen] = useState(false)
  const [mailOpen, setMailOpen] = useState(false)

  // A stale/guest link such as /users/0 must not render an empty detail page
  // (or fire admin requests with an invalid id). Return to the user list.
  useEffect(() => {
    if (!Number.isFinite(userId) || userId <= 0) {
      void navigate({ to: '/users', replace: true })
    }
  }, [userId, navigate])

  const { data, dataUpdatedAt, isLoading, isError, refetch, isFetching } =
    useQuery({
      queryKey: ['user-detail', userId],
      queryFn: async (): Promise<UserDetailPayload | null> => {
        const res: UserDetailResponse = await getUserDetail(userId)
        if (!res.success || !res.data) {
          throw new Error(res.message || t('User could not be loaded.'))
        }
        return res.data
      },
      enabled: Number.isFinite(userId) && userId > 0,
      staleTime: 15_000,
    })

  const handleLiftRestriction = async (kind: 'unban' | 'unsuspend') => {
    try {
      const res = await api.post<{ success: boolean; message?: string }>(
        `/api/user/${userId}/${kind}`
      )
      if (res.data?.success) {
        toast.success(
          kind === 'unban' ? t('User unbanned') : t('User unsuspended')
        )
        void refetch()
      } else {
        toast.error(res.data?.message || t('Operation failed'))
      }
    } catch {
      toast.error(t('Operation failed'))
    }
  }

  const ftLogsQuery = useQuery({
    queryKey: ['user-detail-ft-logs', ftLogTarget?.job_id],
    queryFn: async () => {
      if (!ftLogTarget) return null
      const res = await api.get<{
        success: boolean
        data?: { logs: string; status: string; progress: number }
      }>(`/api/user/fine_tuning/jobs/${ftLogTarget.job_id}/logs`)
      return res.data?.data ?? null
    },
    enabled: Boolean(ftLogTarget),
    refetchInterval: 2500,
  })

  const deleteFtMutation = useMutation({
    mutationFn: async (jobId: string) => {
      const res = await api.delete(`/api/fine_tuning/admin/jobs/${jobId}`)
      if (!res.data?.success) {
        throw new Error(
          res.data?.message || t('Failed to delete fine-tuning job')
        )
      }
    },
    onSuccess: () => {
      toast.success(t('Fine-tuning model deleted'))
      setFtDeleteTarget(null)
      void refetch()
    },
    onError: (err: Error) => {
      toast.error(err.message || t('Failed to delete fine-tuning job'))
    },
  })

  const deleteWarningMutation = useMutation({
    mutationFn: async (warningId: number) => {
      const res = await api.delete(`/api/user/${userId}/warnings/${warningId}`)
      if (!res.data?.success) {
        throw new Error(res.data?.message || t('Failed to delete warning'))
      }
    },
    onSuccess: () => {
      toast.success(t('Warning deleted'))
      setWarningToDelete(null)
      void refetch()
    },
    onError: (err: Error) => {
      toast.error(err.message || t('Failed to delete warning'))
    },
  })

  const hardDeleteMutation = useMutation({
    mutationFn: async () => {
      const res = await api.delete(`/api/user/${userId}`)
      if (!res.data?.success) {
        throw new Error(
          res.data?.message || t('Failed to permanently delete user')
        )
      }
    },
    onSuccess: () => {
      toast.success(t('Deleted user permanently removed'))
      setHardDeleteOpen(false)
      void navigate({ to: '/users', replace: true })
    },
    onError: (err: Error) => {
      toast.error(err.message || t('Failed to permanently delete user'))
    },
  })

  const handleDownloadFtModel = async (jobId: string) => {
    try {
      const res = await api.get(
        `/api/user/fine_tuning/jobs/${jobId}/download`,
        {
          responseType: 'blob',
        }
      )
      const url = window.URL.createObjectURL(new Blob([res.data]))
      const a = document.createElement('a')
      a.href = url
      a.download = `${jobId}.zip`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      window.URL.revokeObjectURL(url)
    } catch {
      toast.error(t('Failed to download model file'))
    }
  }

  if (isLoading) {
    return (
      <div className='flex h-full items-center justify-center p-8'>
        <div className='text-muted-foreground flex items-center gap-2 text-sm'>
          <RefreshCw className='size-4 animate-spin' />
          {t('Loading user…')}
        </div>
      </div>
    )
  }

  if (isError || !data) {
    return (
      <div className='flex h-full flex-col items-center justify-center gap-4 p-8'>
        <p className='text-muted-foreground text-sm'>
          {t('User could not be loaded.')}
        </p>
        <Button variant='outline' onClick={() => navigate({ to: '/users' })}>
          <ArrowLeft className='size-4' />
          {t('Back to users')}
        </Button>
      </div>
    )
  }

  const user = data.user
  const roleConfig = USER_ROLES[user.role as keyof typeof USER_ROLES]
  const isDeleted = Boolean(user.DeletedAt)
  const isBanned = user.status === USER_STATUS.BANNED
  const isSuspended = user.status === USER_STATUS.SUSPENDED
  const isEnabled = user.status === USER_STATUS.ENABLED && !isDeleted
  const canModerate = !isDeleted && user.role < USER_ROLE.ROOT
  const canHardDelete =
    isDeleted &&
    currentUser !== null &&
    currentUser !== undefined &&
    currentUser.role > user.role &&
    hasPermission(currentUser, ADMIN_PERMISSION_RESOURCES.USER, 'delete')
  const canSendMail = Boolean(
    currentUser &&
    currentUser.role > user.role &&
    hasPermission(currentUser, ADMIN_PERMISSION_RESOURCES.USER, 'write')
  )
  const requestsBalance = user.requests_balance
  const tokensBalance = user.tokens_balance
  const fineTuningJobs = data.fine_tuning_jobs ?? []
  const fineTuningStatusVariants: Record<
    string,
    'default' | 'destructive' | undefined
  > = {
    succeeded: 'default',
    failed: 'destructive',
  }
  const warnings = data.warnings ?? []
  const warningCount = data.warnings_total ?? user.warning_count ?? 0
  const lastKnownIp =
    data.last_known_ip ||
    (data.recent_logs ?? []).find((log) => log.ip)?.ip ||
    data.active_sessions.find((session) => session.ip)?.ip ||
    '-'

  const remainingQuota = user.quota ?? 0
  const usedQuota = user.used_quota ?? 0
  const totalQuota = remainingQuota + usedQuota
  const quotaUsedPct =
    totalQuota > 0
      ? Math.min(100, Math.round((usedQuota / totalQuota) * 100))
      : 0

  const avatarStyle = getUserAvatarStyle(user.username || String(user.id))
  let heroAccentClass =
    'from-muted/60 via-muted/20 to-transparent border-border'
  let statusBadgeClass = 'border-border bg-muted text-muted-foreground'
  let statusDotClass = 'bg-muted-foreground'
  let statusLabel = t('Disabled')
  if (isDeleted || isBanned) {
    heroAccentClass =
      'from-red-500/12 via-red-500/4 to-transparent border-red-500/25'
    statusBadgeClass =
      'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400'
    statusDotClass = 'bg-red-500'
    statusLabel = isDeleted ? t('Deleted') : t('Banned')
  } else if (isSuspended) {
    heroAccentClass =
      'from-amber-500/12 via-amber-500/4 to-transparent border-amber-500/25'
    statusBadgeClass =
      'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400'
    statusDotClass = 'bg-amber-500'
    statusLabel = t('Suspended')
  } else if (isEnabled) {
    heroAccentClass =
      'from-emerald-500/10 via-primary/5 to-transparent border-border'
    statusBadgeClass =
      'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
    statusDotClass = 'bg-emerald-500'
    statusLabel = t('Enabled')
  }

  return (
    <div className='flex h-full min-h-0 w-full flex-col overflow-y-auto overscroll-contain'>
      <div className='mx-auto w-full max-w-6xl space-y-5 p-4 pb-16 md:p-6'>
        {/* Top bar */}
        <div className='flex items-center justify-between gap-2'>
          <Button
            variant='ghost'
            size='sm'
            className='-ms-2'
            onClick={() => navigate({ to: '/users' })}
          >
            <ArrowLeft className='size-4' />
            {t('Back to users')}
          </Button>
          <div className='flex flex-wrap items-center gap-2'>
            {canSendMail && (
              <Button
                variant='outline'
                size='sm'
                disabled={!user.email}
                onClick={() => setMailOpen(true)}
              >
                <Mail className='size-4' />
                {t('Send mail')}
              </Button>
            )}
            <Button
              variant='outline'
              size='sm'
              onClick={() => void refetch()}
              disabled={isFetching}
            >
              <RefreshCw
                className={cn('size-4', isFetching && 'animate-spin')}
              />
              {t('Refresh')}
            </Button>
          </div>
        </div>

        {/* Vibrant Hero Header */}
        <div
          className={cn(
            'bg-card relative overflow-hidden rounded-2xl border bg-gradient-to-br p-5 shadow-xs sm:p-6',
            heroAccentClass
          )}
        >
          <div className='flex flex-col gap-5 lg:flex-row lg:items-center lg:justify-between'>
            <div className='flex min-w-0 items-start gap-4'>
              <div className='relative shrink-0'>
                <div
                  className='ring-background flex size-16 items-center justify-center rounded-2xl font-mono text-xl font-bold shadow-sm ring-4'
                  style={avatarStyle}
                >
                  {user.username.slice(0, 2).toUpperCase()}
                </div>
                <span
                  className={cn(
                    'absolute -right-0.5 -bottom-0.5 size-4 rounded-full border-2 border-background',
                    statusDotClass
                  )}
                />
              </div>

              <div className='min-w-0 flex-1 space-y-2'>
                <div className='flex flex-wrap items-center gap-2'>
                  <h1 className='truncate text-2xl font-bold tracking-tight'>
                    {user.display_name || user.username}
                  </h1>
                  {roleConfig && (
                    <Badge
                      variant='secondary'
                      className='bg-primary/10 text-primary border-primary/20 gap-1 border'
                    >
                      <roleConfig.icon size={12} />
                      {t(roleConfig.labelKey)}
                    </Badge>
                  )}
                  <Badge
                    variant='outline'
                    className={cn('font-semibold', statusBadgeClass)}
                  >
                    {statusLabel}
                  </Badge>
                  {user.group && (
                    <Badge
                      variant='outline'
                      className='border-indigo-500/30 bg-indigo-500/10 font-mono text-xs text-indigo-700 dark:text-indigo-300'
                    >
                      {user.group}
                    </Badge>
                  )}
                  {data.two_fa_enabled && (
                    <Badge
                      variant='outline'
                      className='gap-1 border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
                    >
                      <ShieldCheck className='size-3' />
                      2FA
                    </Badge>
                  )}
                  {warningCount > 0 && (
                    <Badge
                      variant='outline'
                      className='gap-1 border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-400'
                    >
                      <AlertTriangle className='size-3' />
                      {t('{{count}} warnings', { count: warningCount })}
                    </Badge>
                  )}
                </div>

                <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
                  <span className='text-foreground/80 font-mono font-medium'>
                    @{user.username} · #{user.id}
                  </span>
                  {user.email && (
                    <span className='inline-flex items-center gap-1'>
                      <Mail className='size-3.5 text-sky-500' />
                      {user.email}
                    </span>
                  )}
                  <span className='inline-flex items-center gap-1 font-mono'>
                    <Globe className='size-3.5 text-indigo-500' />
                    {lastKnownIp}
                  </span>
                  <span className='inline-flex items-center gap-1'>
                    <Calendar className='size-3.5 text-emerald-500' />
                    {t('Created At')}:{' '}
                    {user.created_at ? formatTimestamp(user.created_at) : '-'}
                  </span>
                  <span className='inline-flex items-center gap-1'>
                    <Clock className='size-3.5 text-amber-500' />
                    {t('Last Login')}:{' '}
                    {user.last_login_at
                      ? formatTimestampRelative(user.last_login_at)
                      : '-'}
                  </span>
                </div>

                {user.remark && (
                  <p className='bg-background/70 text-muted-foreground inline-flex max-w-full items-center rounded-lg border px-2.5 py-1 text-xs'>
                    {user.remark}
                  </p>
                )}
              </div>
            </div>

            {canModerate && (
              <div className='flex shrink-0 flex-wrap items-center gap-2'>
                <UserArchiveDownload
                  key={userId}
                  userId={userId}
                  targetRole={user.role}
                  username={user.display_name || user.username}
                />
                <Button
                  size='sm'
                  variant='outline'
                  className='border-amber-500/35 bg-amber-500/10 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300'
                  onClick={() => setGovMode('warn')}
                >
                  <AlertTriangle className='size-3.5' />
                  {t('Send Warning')}
                </Button>
                {isSuspended ? (
                  <Button
                    size='sm'
                    variant='outline'
                    className='border-emerald-500/35 bg-emerald-500/10 text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300'
                    onClick={() => void handleLiftRestriction('unsuspend')}
                  >
                    <CheckCircle2 className='size-3.5' />
                    {t('Unsuspend')}
                  </Button>
                ) : (
                  <Button
                    size='sm'
                    variant='outline'
                    className='border-orange-500/35 bg-orange-500/10 text-orange-700 hover:bg-orange-500/20 dark:text-orange-300'
                    onClick={() => setGovMode('suspend')}
                  >
                    <Clock className='size-3.5' />
                    {t('Suspend')}
                  </Button>
                )}
                {isBanned ? (
                  <Button
                    size='sm'
                    variant='outline'
                    className='border-emerald-500/35 bg-emerald-500/10 text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300'
                    onClick={() => void handleLiftRestriction('unban')}
                  >
                    <CheckCircle2 className='size-3.5' />
                    {t('Unban')}
                  </Button>
                ) : (
                  <Button
                    size='sm'
                    variant='destructive'
                    onClick={() => setGovMode('ban')}
                  >
                    <Ban className='size-3.5' />
                    {t('Ban')}
                  </Button>
                )}
              </div>
            )}
            {canHardDelete && (
              <Button
                size='icon-sm'
                variant='destructive'
                title={t('Permanently delete')}
                aria-label={t('Permanently delete')}
                onClick={() => setHardDeleteOpen(true)}
              >
                <Trash2 className='size-3.5' />
              </Button>
            )}
          </div>

          {(isBanned || isSuspended) && (
            <div className='mt-4 flex items-start gap-3 rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-3 text-xs'>
              <ShieldAlert className='mt-0.5 size-4 shrink-0 text-red-600 dark:text-red-400' />
              <div className='min-w-0 flex-1 space-y-0.5'>
                <div className='font-semibold text-red-700 dark:text-red-300'>
                  {isBanned ? t('Active Ban') : t('Active Suspension')}
                  {((isBanned ? user.ban_until : user.suspended_until) ?? 0) > 0
                    ? ` · ${t('Until')} ${formatTimestamp((isBanned ? user.ban_until : user.suspended_until) ?? 0)}`
                    : ` · ${t('Permanent / Indefinite')}`}
                </div>
                <p className='text-foreground/90 whitespace-pre-wrap'>
                  {(isBanned ? user.ban_reason : user.suspend_reason) || '-'}
                </p>
              </div>
            </div>
          )}
        </div>

        {/* Colorful 6-Card KPI Strip */}
        <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6'>
          <MetricCard
            icon={<Coins />}
            tone='success'
            accentBorder='border-emerald-500/20'
            label={t('Remaining quota')}
            value={formatQuota(remainingQuota)}
            subtitle={`${t('Total quota')}: ${formatQuota(totalQuota)}`}
          />
          <MetricCard
            icon={<Wallet />}
            tone='info'
            accentBorder='border-sky-500/20'
            label={t('Used quota')}
            value={formatQuota(usedQuota)}
            subtitle={`${quotaUsedPct}% ${t('Used')}`}
          />
          <MetricCard
            icon={<Gift />}
            tone='chart-4'
            accentBorder='border-violet-500/20'
            label={t('Referral balance')}
            value={formatQuota(user.referral_quota ?? 0)}
            subtitle={`${t('Used')}: ${formatQuota(user.referral_used_display ?? 0)}`}
          />
          <MetricCard
            icon={<Activity />}
            tone='warning'
            accentBorder='border-amber-500/20'
            label={t('Requests')}
            value={(user.request_count ?? 0).toLocaleString()}
            subtitle={
              requestsBalance !== undefined
                ? `${t('Requests balance')}: ${requestsBalance.toLocaleString()}`
                : `${t('Logs')}: ${data.recent_logs_total.toLocaleString()}`
            }
          />
          <MetricCard
            icon={<MonitorSmartphone />}
            tone='primary'
            accentBorder='border-indigo-500/20'
            label={t('Active sessions')}
            value={String(data.active_sessions_count)}
            subtitle={
              data.two_fa_enabled
                ? `2FA ${t('Enabled')}`
                : `2FA ${t('Disabled')}`
            }
          />
          <MetricCard
            icon={<Headphones />}
            tone='chart-5'
            accentBorder='border-rose-500/20'
            label={t('Tickets')}
            value={String(data.tickets_count)}
            subtitle={`${t('Invited users')}: ${user.aff_count ?? 0}`}
          />
        </div>

        {/* Live Group Request Rate Limit Box */}
        {data.rate_limit?.enabled && (
          <GroupRateLimitCard
            statusOverride={data.rate_limit}
            syncedAtMs={dataUpdatedAt}
          />
        )}

        {/* Tabbed Detail Workspace */}
        <Tabs defaultValue='overview' className='space-y-4'>
          <div className='overflow-x-auto pb-1'>
            <TabsList className='bg-muted/70 h-10 w-max min-w-full justify-start gap-1 rounded-xl p-1 sm:w-auto sm:min-w-0'>
              <TabsTrigger value='overview' className='gap-1.5 px-3'>
                {t('Overview')}
              </TabsTrigger>
              <TabsTrigger value='usage' className='gap-1.5 px-3'>
                {t('Usage Logs & API Keys')}
                {data.recent_logs_total > 0 && (
                  <Badge
                    variant='secondary'
                    className='px-1.5 py-0 text-[10px]'
                  >
                    {data.recent_logs_total}
                  </Badge>
                )}
              </TabsTrigger>
              <TabsTrigger value='security' className='gap-1.5 px-3'>
                {t('Security & Sessions')}
                {data.active_sessions_count > 0 && (
                  <Badge
                    variant='secondary'
                    className='px-1.5 py-0 text-[10px]'
                  >
                    {data.active_sessions_count}
                  </Badge>
                )}
              </TabsTrigger>
              <TabsTrigger value='subscriptions' className='gap-1.5 px-3'>
                {t('Subscriptions & Models')}
                {data.subscriptions.length + fineTuningJobs.length > 0 && (
                  <Badge
                    variant='secondary'
                    className='px-1.5 py-0 text-[10px]'
                  >
                    {data.subscriptions.length + fineTuningJobs.length}
                  </Badge>
                )}
              </TabsTrigger>
              {canModerate && (
                <TabsTrigger value='moderation' className='gap-1.5 px-3'>
                  {t('Moderation & Warnings')}
                  {warningCount > 0 && (
                    <Badge
                      variant='destructive'
                      className='px-1.5 py-0 text-[10px]'
                    >
                      {warningCount}
                    </Badge>
                  )}
                </TabsTrigger>
              )}
            </TabsList>
          </div>

          {/* Overview Tab */}
          <TabsContent value='overview' className='space-y-4'>
            <div className='grid items-start gap-4 xl:grid-cols-2'>
              <TitledCard
                title={t('Account')}
                description={t(
                  'Profile identity, access role, and linked providers'
                )}
                icon={<UserCircle2 />}
                iconTone='info'
                disableHoverEffect
              >
                <dl className='divide-border divide-y'>
                  <DetailRow label={t('ID')} value={`#${user.id}`} mono />
                  <DetailRow
                    label={t('Username')}
                    value={`@${user.username}`}
                    mono
                  />
                  <DetailRow
                    label={t('Display name')}
                    value={user.display_name || '-'}
                  />
                  <DetailRow label={t('Email')} value={user.email || '-'} />
                  <DetailRow label={t('IP address')} value={lastKnownIp} mono />
                  <DetailRow
                    label={t('Group')}
                    value={
                      <Badge variant='secondary' className='font-mono text-xs'>
                        {user.group || 'default'}
                      </Badge>
                    }
                  />
                  <DetailRow
                    label={t('Role')}
                    value={
                      roleConfig ? t(roleConfig.labelKey) : String(user.role)
                    }
                  />
                  <DetailRow
                    label={t('Created At')}
                    value={
                      user.created_at ? formatTimestamp(user.created_at) : '-'
                    }
                  />
                  <DetailRow
                    label={t('Last Login')}
                    value={
                      user.last_login_at
                        ? formatTimestamp(user.last_login_at)
                        : '-'
                    }
                  />
                  <DetailRow
                    label={t('Affiliate code')}
                    value={user.aff_code || '-'}
                    mono
                  />
                  <DetailRow
                    label={t('Stripe customer')}
                    value={user.stripe_customer || '-'}
                    mono
                  />
                  {user.github_id && (
                    <DetailRow
                      label={t('GitHub')}
                      value={user.github_id}
                      mono
                    />
                  )}
                  {user.oidc_id && (
                    <DetailRow label={t('OIDC')} value={user.oidc_id} mono />
                  )}
                  {user.wechat_id && (
                    <DetailRow
                      label={t('WeChat')}
                      value={user.wechat_id}
                      mono
                    />
                  )}
                  {user.telegram_id && (
                    <DetailRow
                      label={t('Telegram')}
                      value={user.telegram_id}
                      mono
                    />
                  )}
                  {user.linux_do_id && (
                    <DetailRow
                      label={t('Linux.do')}
                      value={user.linux_do_id}
                      mono
                    />
                  )}
                  <DetailRow
                    label={t('Deleted')}
                    value={
                      isDeleted ? (
                        <Badge variant='destructive'>{t('Yes')}</Badge>
                      ) : (
                        <Badge
                          variant='outline'
                          className='border-emerald-500/30 text-emerald-600'
                        >
                          {t('No')}
                        </Badge>
                      )
                    }
                  />
                </dl>
              </TitledCard>

              <TitledCard
                title={t('Quota & balance')}
                description={t(
                  'Wallet funds, consumption progress, and referral balances'
                )}
                icon={<Wallet />}
                iconTone='success'
                disableHoverEffect
              >
                <div className='bg-muted/35 mb-4 space-y-2 rounded-xl border p-3.5'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='text-muted-foreground font-medium'>
                      {t('Quota utilization')}
                    </span>
                    <span className='font-semibold tabular-nums'>
                      {quotaUsedPct}%
                    </span>
                  </div>
                  <Progress value={quotaUsedPct} className='h-2' />
                  <div className='text-muted-foreground flex justify-between text-[11px] tabular-nums'>
                    <span>
                      {t('Used quota')}: {formatQuota(usedQuota)}
                    </span>
                    <span>
                      {t('Remaining quota')}: {formatQuota(remainingQuota)}
                    </span>
                  </div>
                </div>

                <dl className='divide-border divide-y'>
                  <DetailRow
                    label={t('Remaining quota')}
                    value={
                      <span className='font-semibold text-emerald-600 dark:text-emerald-400'>
                        {formatQuota(remainingQuota)}
                      </span>
                    }
                  />
                  <DetailRow
                    label={t('Used quota')}
                    value={formatQuota(usedQuota)}
                  />
                  <DetailRow
                    label={t('Total quota')}
                    value={formatQuota(totalQuota)}
                  />
                  <DetailRow
                    label={t('Requests')}
                    value={(user.request_count ?? 0).toLocaleString()}
                  />
                  {requestsBalance !== undefined && (
                    <DetailRow
                      label={t('Requests balance')}
                      value={requestsBalance.toLocaleString()}
                    />
                  )}
                  {tokensBalance !== undefined && (
                    <DetailRow
                      label={t('Tokens balance')}
                      value={tokensBalance.toLocaleString()}
                    />
                  )}
                  <DetailRow
                    label={t('Referral balance')}
                    value={
                      <span className='font-semibold text-violet-600 dark:text-violet-400'>
                        {formatQuota(user.referral_quota ?? 0)}
                        <span className='text-muted-foreground font-normal'>
                          {' '}
                          / {formatQuota(user.referral_display ?? 0)}
                        </span>
                      </span>
                    }
                  />
                  <DetailRow
                    label={t('Used Referral Balance')}
                    value={formatQuota(user.referral_used_display ?? 0)}
                  />
                  <DetailRow
                    label={t('Referral (available to spend)')}
                    value={formatQuota(user.aff_quota ?? 0)}
                  />
                  <DetailRow
                    label={t('Invitation revenue (all time)')}
                    value={formatQuota(user.aff_history_quota ?? 0)}
                  />
                  {(user.inviter_id ?? 0) > 0 && (
                    <DetailRow
                      label={t('Invited by')}
                      value={
                        <button
                          className='text-primary font-mono underline-offset-2 hover:underline'
                          onClick={() =>
                            navigate({
                              to: '/users/$id',
                              params: { id: String(user.inviter_id) },
                            })
                          }
                          type='button'
                        >
                          #{user.inviter_id}
                        </button>
                      }
                    />
                  )}
                </dl>
              </TitledCard>
            </div>

            {user.admin_permissions &&
              Object.keys(user.admin_permissions).length > 0 && (
                <TitledCard
                  title={t('Admin permissions')}
                  description={t(
                    'Explicitly granted administrative capabilities'
                  )}
                  icon={<Shield />}
                  iconTone='primary'
                  disableHoverEffect
                >
                  <div className='flex flex-wrap gap-1.5'>
                    {Object.entries(user.admin_permissions).flatMap(
                      ([resource, actions]) =>
                        Object.entries(actions)
                          .filter(([, granted]) => granted)
                          .map(([action]) => (
                            <Badge
                              key={`${resource}:${action}`}
                              variant='secondary'
                              className='border-primary/20 bg-primary/10 text-primary border font-mono text-[11px]'
                            >
                              {resource}:{action}
                            </Badge>
                          ))
                    )}
                  </div>
                </TitledCard>
              )}
          </TabsContent>

          {/* Usage & API Keys Tab */}
          <TabsContent value='usage' className='space-y-4'>
            <UserUsageLogsCard
              userId={user.id}
              totalHint={data.recent_logs_total}
            />
            <UserApiKeysCard userId={user.id} />
          </TabsContent>

          {/* Security & Sessions Tab */}
          <TabsContent value='security' className='space-y-4'>
            <div className='grid items-start gap-4 xl:grid-cols-2'>
              <TitledCard
                title={t('Security')}
                description={t(
                  'Two-factor authentication and active dashboard sessions'
                )}
                icon={<ShieldCheck />}
                iconTone='info'
                disableHoverEffect
              >
                <div className='space-y-4'>
                  <div className='bg-muted/35 flex items-center justify-between rounded-xl border px-4 py-3'>
                    <div className='space-y-0.5'>
                      <div className='text-sm font-medium'>
                        {t('Two-factor authentication')}
                      </div>
                      <div className='text-muted-foreground text-xs'>
                        {data.two_fa_enabled
                          ? t('Protected with TOTP verification')
                          : t('Not configured on this account')}
                      </div>
                    </div>
                    {data.two_fa_enabled ? (
                      <Badge className='gap-1 bg-emerald-600 text-white hover:bg-emerald-600'>
                        <BadgeCheck className='size-3.5' />
                        {t('Enabled')}
                      </Badge>
                    ) : (
                      <Badge variant='secondary'>{t('Disabled')}</Badge>
                    )}
                  </div>

                  {data.active_sessions.length === 0 ? (
                    <p className='text-muted-foreground text-sm'>
                      {t('No active sessions.')}
                    </p>
                  ) : (
                    <div className='space-y-2.5'>
                      <div className='text-muted-foreground text-xs font-semibold tracking-wide uppercase'>
                        {t('Active sessions')} ({data.active_sessions_count})
                      </div>
                      {data.active_sessions.map((session) => (
                        <div
                          key={session.sid}
                          className='bg-muted/20 space-y-1.5 rounded-xl border p-3 text-xs'
                        >
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <div className='flex items-center gap-2'>
                              <Badge
                                variant='outline'
                                className='border-sky-500/30 bg-sky-500/10 font-mono text-[10px] text-sky-700 dark:text-sky-300'
                              >
                                {session.login_method || 'web'}
                              </Badge>
                              <span className='font-mono font-medium'>
                                {session.sid.slice(0, 10)}…
                              </span>
                            </div>
                            <span className='text-muted-foreground font-mono'>
                              {session.ip || '-'}
                            </span>
                          </div>
                          <div className='text-muted-foreground line-clamp-1 font-mono text-[11px]'>
                            {session.user_agent || '-'}
                          </div>
                          <div className='text-muted-foreground flex flex-wrap justify-between gap-2 text-[11px]'>
                            <span>
                              {t('Last active')}:{' '}
                              {formatTimestampRelative(session.last_active_at)}
                            </span>
                            <span>
                              {t('Expires')}:{' '}
                              {formatTimestamp(session.expires_at)}
                            </span>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </TitledCard>

              <TitledCard
                title={t('OAuth bindings')}
                description={t(
                  'External identity providers linked to this user'
                )}
                icon={<Link2 />}
                iconTone='primary'
                disableHoverEffect
              >
                {data.oauth_bindings.length === 0 ? (
                  <p className='text-muted-foreground text-sm'>
                    {t('No OAuth bindings linked to this account.')}
                  </p>
                ) : (
                  <div className='space-y-2.5'>
                    {data.oauth_bindings.map((binding) => (
                      <div
                        key={binding.id}
                        className='bg-muted/20 flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3.5 py-2.5 text-xs'
                      >
                        <Badge variant='secondary' className='font-mono'>
                          {t('Provider')} #{binding.provider_id}
                        </Badge>
                        <span className='max-w-[45%] truncate font-mono text-[11px]'>
                          {binding.provider_user_id}
                        </span>
                        <span className='text-muted-foreground text-[11px]'>
                          {binding.created_at
                            ? formatTimestamp(
                                Date.parse(binding.created_at) / 1000
                              )
                            : '-'}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </TitledCard>
            </div>
          </TabsContent>

          {/* Subscriptions & Fine-Tuned Models Tab */}
          <TabsContent value='subscriptions' className='space-y-4'>
            <TitledCard
              title={t('Subscriptions')}
              description={t('Active and historical subscription plans')}
              icon={<CreditCard />}
              iconTone='chart-4'
              disableHoverEffect
            >
              {data.subscriptions.length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t('This user has no subscriptions.')}
                </p>
              ) : (
                <div className='grid gap-3 md:grid-cols-2'>
                  {data.subscriptions.map((entry) => {
                    const sub = entry.subscription
                    const usedPct =
                      sub.amount_total > 0
                        ? Math.min(
                            100,
                            Math.round(
                              (sub.amount_used / sub.amount_total) * 100
                            )
                          )
                        : 0
                    const isActive = sub.status === 'active'
                    return (
                      <div
                        key={sub.id}
                        className={cn(
                          'space-y-3 rounded-xl border p-4 text-xs',
                          isActive
                            ? 'border-emerald-500/25 bg-emerald-500/5'
                            : 'bg-muted/20'
                        )}
                      >
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <span className='text-sm font-semibold'>
                            {t('Plan')} #{sub.plan_id}
                          </span>
                          <Badge
                            variant={isActive ? 'outline' : 'secondary'}
                            className={cn(
                              isActive &&
                                'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
                            )}
                          >
                            {sub.status}
                          </Badge>
                        </div>
                        <div className='space-y-1'>
                          <div className='flex justify-between text-[11px]'>
                            <span className='text-muted-foreground'>
                              {t('Quota')}
                            </span>
                            <span className='font-mono font-semibold'>
                              {usedPct}%
                            </span>
                          </div>
                          <Progress value={usedPct} className='h-1.5' />
                        </div>
                        <div className='text-muted-foreground grid grid-cols-3 gap-2'>
                          <div>
                            <div className='text-[10px] uppercase'>
                              {t('Source')}
                            </div>
                            <div className='text-foreground font-mono'>
                              {sub.source}
                            </div>
                          </div>
                          <div>
                            <div className='text-[10px] uppercase'>
                              {t('Starts')}
                            </div>
                            <div className='text-foreground font-mono'>
                              {formatTimestamp(sub.start_time)}
                            </div>
                          </div>
                          <div>
                            <div className='text-[10px] uppercase'>
                              {t('Ends')}
                            </div>
                            <div className='text-foreground font-mono'>
                              {formatTimestamp(sub.end_time)}
                            </div>
                          </div>
                        </div>
                      </div>
                    )
                  })}
                </div>
              )}
            </TitledCard>

            <TitledCard
              title={t('Fine-Tuned Models')}
              description={t('Training jobs, artifacts, and console output')}
              icon={<Sparkles />}
              iconTone='primary'
              action={
                <Badge variant='secondary' className='tabular-nums'>
                  {fineTuningJobs.length}
                </Badge>
              }
              disableHoverEffect
            >
              {fineTuningJobs.length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t('No fine-tuning jobs yet.')}
                </p>
              ) : (
                <div className='overflow-x-auto'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('Model')}</TableHead>
                        <TableHead>{t('Base Model')}</TableHead>
                        <TableHead>{t('Method')}</TableHead>
                        <TableHead>{t('Accelerator')}</TableHead>
                        <TableHead>{t('Status')}</TableHead>
                        <TableHead className='text-right'>
                          {t('Estimated Cost')}
                        </TableHead>
                        <TableHead className='text-right'>
                          {t('Actions')}
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {fineTuningJobs.map((job) => (
                        <TableRow key={job.job_id}>
                          <TableCell className='font-mono text-xs font-medium'>
                            <div
                              className='max-w-[240px] truncate'
                              title={job.fine_tuned_model}
                            >
                              {job.fine_tuned_model || job.job_id}
                            </div>
                            <div className='text-muted-foreground text-[11px]'>
                              {job.job_id} · {formatTimestamp(job.created_at)}
                            </div>
                          </TableCell>
                          <TableCell
                            className='max-w-[180px] truncate text-xs'
                            title={job.model}
                          >
                            {job.model}
                          </TableCell>
                          <TableCell className='text-xs uppercase'>
                            {job.method || 'lora'}
                            {job.task_type ? ` / ${job.task_type}` : ''}
                          </TableCell>
                          <TableCell className='text-xs'>
                            {job.gpu || 'CPU'}
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant={
                                fineTuningStatusVariants[job.status] ??
                                'secondary'
                              }
                              className='text-[10px]'
                            >
                              {job.status === 'running' && job.progress
                                ? `${t('Running')} (${job.progress}%)`
                                : t(
                                    job.status.charAt(0).toUpperCase() +
                                      job.status.slice(1)
                                  )}
                            </Badge>
                          </TableCell>
                          <TableCell className='text-right font-mono text-xs tabular-nums'>
                            {formatCurrencyFromUSD(job.estimated_cost_usd)}
                          </TableCell>
                          <TableCell className='text-right'>
                            <div className='flex items-center justify-end gap-1'>
                              <Button
                                variant='ghost'
                                size='icon'
                                title={t('View Console')}
                                onClick={() => setFtLogTarget(job)}
                              >
                                <Terminal className='h-4 w-4' />
                              </Button>
                              {job.status === 'succeeded' &&
                                job.has_model_file && (
                                  <Button
                                    variant='ghost'
                                    size='icon'
                                    title={t('Download (.zip)')}
                                    onClick={() =>
                                      void handleDownloadFtModel(job.job_id)
                                    }
                                  >
                                    <Download className='h-4 w-4' />
                                  </Button>
                                )}
                              <Button
                                variant='ghost'
                                size='icon'
                                className='text-destructive hover:text-destructive'
                                title={t('Delete')}
                                onClick={() => setFtDeleteTarget(job)}
                              >
                                <Trash2 className='h-4 w-4' />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </TitledCard>
          </TabsContent>

          {/* Moderation & Warnings Tab */}
          {canModerate && (
            <TabsContent value='moderation' className='space-y-4'>
              <TitledCard
                title={`${t('Moderation & Warnings')} (${warningCount})`}
                description={t(
                  'Account restrictions and recorded moderator warnings'
                )}
                icon={<AlertTriangle />}
                iconTone='warning'
                disableHoverEffect
                action={
                  <div className='flex flex-wrap items-center gap-2'>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => setGovMode('warn')}
                    >
                      <AlertTriangle className='size-3.5' />
                      {t('Send Warning')}
                    </Button>
                    {isSuspended ? (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => void handleLiftRestriction('unsuspend')}
                      >
                        <CheckCircle2 className='size-3.5' />
                        {t('Unsuspend')}
                      </Button>
                    ) : (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => setGovMode('suspend')}
                      >
                        <Clock className='size-3.5' />
                        {t('Suspend')}
                      </Button>
                    )}
                    {isBanned ? (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => void handleLiftRestriction('unban')}
                      >
                        <CheckCircle2 className='size-3.5' />
                        {t('Unban')}
                      </Button>
                    ) : (
                      <Button
                        size='sm'
                        variant='destructive'
                        onClick={() => setGovMode('ban')}
                      >
                        <Ban className='size-3.5' />
                        {t('Ban')}
                      </Button>
                    )}
                  </div>
                }
              >
                <div className='space-y-3'>
                  {warnings.length === 0 ? (
                    <p className='text-muted-foreground text-sm'>
                      {t('No warnings recorded for this account.')}
                    </p>
                  ) : (
                    <div className='space-y-2.5'>
                      {warnings.map((w) => (
                        <div
                          key={w.id}
                          className='flex flex-col gap-2 rounded-xl border border-amber-500/25 bg-amber-500/5 px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between'
                        >
                          <div className='space-y-1'>
                            <div className='text-sm font-medium'>
                              {w.reason}
                            </div>
                            <div className='text-muted-foreground text-[11px]'>
                              {t('Issued by')}{' '}
                              {w.admin_name || `#${w.admin_id}`}
                            </div>
                          </div>
                          <div className='flex shrink-0 items-center gap-2'>
                            <span className='text-muted-foreground font-mono text-[11px]'>
                              {formatTimestamp(w.created_at)}
                            </span>
                            <Button
                              type='button'
                              variant='ghost'
                              size='icon'
                              className='text-muted-foreground hover:text-destructive h-7 w-7'
                              title={t('Delete warning')}
                              onClick={() => setWarningToDelete(w)}
                            >
                              <Trash2 className='h-3.5 w-3.5' />
                            </Button>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </TitledCard>
            </TabsContent>
          )}
        </Tabs>
      </div>

      {canSendMail && (
        <MailDialog
          key={userId}
          open={mailOpen}
          onOpenChange={setMailOpen}
          directRecipient={{
            id: user.id,
            username: user.username,
            email: user.email ?? '',
          }}
        />
      )}
      <UserGovernanceActionDialog
        open={Boolean(govMode)}
        mode={govMode}
        userId={user.id}
        username={user.username}
        onOpenChange={(open) => {
          if (!open) setGovMode(null)
        }}
        onSuccess={() => void refetch()}
      />

      {/* Fine-Tuning Logs Dialog */}
      <Dialog
        open={Boolean(ftLogTarget)}
        onOpenChange={(open) => {
          if (!open) setFtLogTarget(null)
        }}
      >
        <DialogContent className='flex max-h-[85vh] flex-col sm:max-w-3xl'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <Terminal className='h-4 w-4' />
              {t('Training Console')}
            </DialogTitle>
            <DialogDescription className='font-mono text-xs'>
              {ftLogTarget?.fine_tuned_model || ftLogTarget?.job_id}
            </DialogDescription>
          </DialogHeader>
          <pre className='h-96 overflow-y-auto rounded-lg border bg-zinc-950 p-3.5 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-zinc-100'>
            {ftLogsQuery.isLoading
              ? t('Loading logs...')
              : ftLogsQuery.data?.logs ||
                t('Waiting for training worker output...')}
          </pre>
          <DialogFooter>
            <Button variant='outline' onClick={() => setFtLogTarget(null)}>
              {t('Close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(warningToDelete)}
        onOpenChange={(open) => {
          if (!open) setWarningToDelete(null)
        }}
        title={t('Delete warning?')}
        desc={t(
          'This warning will be permanently removed from the account and the warning counter will be recalculated. Continue?'
        )}
        destructive
        isLoading={deleteWarningMutation.isPending}
        handleConfirm={() => {
          if (warningToDelete) {
            deleteWarningMutation.mutate(warningToDelete.id)
          }
        }}
        confirmText={t('Delete')}
      />

      <ConfirmDialog
        open={hardDeleteOpen}
        onOpenChange={setHardDeleteOpen}
        title={t('Permanently delete deleted user?')}
        desc={t(
          'This permanently removes the archived account and its remaining user-owned records. This action cannot be undone.'
        )}
        destructive
        isLoading={hardDeleteMutation.isPending}
        handleConfirm={() => hardDeleteMutation.mutate()}
        confirmText={t('Permanently delete')}
      />

      {/* Delete Fine-Tuned Model Confirm Dialog */}
      <ConfirmDialog
        open={Boolean(ftDeleteTarget)}
        onOpenChange={(open) => {
          if (!open) setFtDeleteTarget(null)
        }}
        title={t('Delete fine-tuned model?')}
        desc={t(
          'Are you sure you want to delete "{{model}}"? Training logs, checkpoints, and saved model files will be permanently removed.',
          {
            model:
              ftDeleteTarget?.fine_tuned_model || ftDeleteTarget?.job_id || '',
          }
        )}
        destructive
        isLoading={deleteFtMutation.isPending}
        handleConfirm={() => {
          if (ftDeleteTarget) {
            deleteFtMutation.mutate(ftDeleteTarget.job_id)
          }
        }}
        confirmText={t('Delete')}
      />
    </div>
  )
}
