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
import {
  AlertTriangle,
  ArrowLeft,
  BadgeCheck,
  Ban,
  CheckCircle2,
  Clock,
  Coins,
  Download,
  Headphones,
  Loader2,
  MonitorSmartphone,
  RefreshCw,
  ShieldCheck,
  Terminal,
  Trash2,
  Users,
  UsersRound,
  Wallet,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from '@tanstack/react-router'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { LOG_TYPES, LOG_TYPE_ENUM } from '@/features/usage-logs/constants'
import {
  UserGovernanceActionDialog,
  type GovernanceActionMode,
} from '@/features/users/components/user-governance-dialogs'
import { USER_ROLE, USER_ROLES, USER_STATUS } from '@/features/users/constants'
import { api } from '@/lib/api'
import { formatCurrencyFromUSD } from '@/lib/currency'
import {
  formatQuota,
  formatTimestamp,
  formatTimestampRelative,
} from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  getUserDetail,
  getUserDetailLogs,
  type UserDetailFineTuningJob,
  type UserDetailPayload,
  type UserDetailResponse,
} from './api'
import { UserApiKeysCard } from './components/user-api-keys-card'

const LOG_TYPE_LABEL: Record<number, string> = Object.fromEntries(
  LOG_TYPES.map((entry) => [entry.value, entry.label])
)

function DetailRow(props: { label: string; value: React.ReactNode; mono?: boolean }) {
  return (
    <div className='grid grid-cols-[130px_minmax(0,1fr)] items-baseline gap-3 py-1.5 text-sm'>
      <dt className='text-muted-foreground text-xs'>{props.label}</dt>
      <dd className={cn('min-w-0 break-words', props.mono && 'font-mono text-xs')}>
        {props.value}
      </dd>
    </div>
  )
}

function StatChip(props: {
  icon: React.ReactNode
  label: string
  value: React.ReactNode
}) {
  return (
    <div className='bg-card flex flex-col items-center gap-1 rounded-xl border p-3 text-center shadow-sm'>
      <span className='text-muted-foreground'>{props.icon}</span>
      <span className='text-lg leading-6 font-semibold tabular-nums'>{props.value}</span>
      <span className='text-muted-foreground text-[11px]'>{props.label}</span>
    </div>
  )
}

export function UserDetail() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { id: rawId } = useParams({ from: '/_authenticated/users/$id' })
  const userId = Number(rawId)
  const [ftLogTarget, setFtLogTarget] = useState<UserDetailFineTuningJob | null>(
    null
  )
  const [ftDeleteTarget, setFtDeleteTarget] =
    useState<UserDetailFineTuningJob | null>(null)
  const [govMode, setGovMode] = useState<GovernanceActionMode>(null)
  const [logsPage, setLogsPage] = useState(1)
  const [logsPageSize, setLogsPageSize] = useState(15)

  const { data, isLoading, isError, refetch, isFetching } = useQuery({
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

  const logsPageQuery = useQuery({
    queryKey: ['user-detail-logs', userId, logsPage, logsPageSize],
    queryFn: async () => {
      const res = await getUserDetailLogs(userId, logsPage, logsPageSize)
      if (!res.success || !res.data) {
        return { items: [], total: 0, page: logsPage, page_size: logsPageSize }
      }
      return res.data
    },
    enabled: Number.isFinite(userId) && userId > 0,
    staleTime: 10_000,
  })

  const handleLiftRestriction = async (kind: 'unban' | 'unsuspend') => {
    try {
      const res = await api.post<{ success: boolean; message?: string }>(
        `/api/user/${userId}/${kind}`
      )
      if (res.data?.success) {
        toast.success(kind === 'unban' ? t('User unbanned') : t('User unsuspended'))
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

  const handleDownloadFtModel = async (jobId: string) => {
    try {
      const res = await api.get(`/api/user/fine_tuning/jobs/${jobId}/download`, {
        responseType: 'blob',
      })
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
        <p className='text-muted-foreground text-sm'>{t('User could not be loaded.')}</p>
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
  const requestsBalance = user.requests_balance
  const tokensBalance = user.tokens_balance
  const fineTuningJobs = data.fine_tuning_jobs ?? []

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
          <Button
            variant='outline'
            size='sm'
            onClick={() => void refetch()}
            disabled={isFetching}
          >
            <RefreshCw className={cn('size-4', isFetching && 'animate-spin')} />
            {t('Refresh')}
          </Button>
        </div>

        {/* Hero */}
        <div className='bg-card rounded-xl border p-5 shadow-sm'>
          <div className='flex flex-wrap items-center gap-4'>
            <div className='bg-muted text-foreground flex size-14 shrink-0 items-center justify-center rounded-xl font-mono text-xl font-semibold'>
              {user.username.slice(0, 2).toUpperCase()}
            </div>
            <div className='min-w-0 flex-1 space-y-1.5'>
              <div className='flex flex-wrap items-center gap-2'>
                <h1 className='text-xl font-semibold tracking-tight'>
                  {user.display_name || user.username}
                </h1>
                {roleConfig && (
                  <Badge variant='secondary' className='gap-1'>
                    <roleConfig.icon size={12} />
                    {t(roleConfig.labelKey)}
                  </Badge>
                )}
                <Badge
                  variant='outline'
                  className={cn(
                    isDeleted || user.status === USER_STATUS.BANNED
                      ? 'text-destructive border-destructive/40'
                      : user.status === USER_STATUS.SUSPENDED
                        ? 'border-amber-500/40 text-amber-600 dark:text-amber-400'
                        : user.status === USER_STATUS.ENABLED
                          ? 'text-emerald-600'
                          : 'text-muted-foreground'
                  )}
                >
                  {isDeleted
                    ? t('Deleted')
                    : user.status === USER_STATUS.BANNED
                      ? t('Banned')
                      : user.status === USER_STATUS.SUSPENDED
                        ? t('Suspended')
                        : user.status === USER_STATUS.ENABLED
                          ? t('Enabled')
                          : t('Disabled')}
                </Badge>
                {(user.warning_count ?? 0) > 0 && (
                  <Badge
                    variant='outline'
                    className='gap-1 border-amber-500/40 text-amber-700 dark:text-amber-400'
                  >
                    <AlertTriangle className='size-3' />
                    {t('{{count}} warnings', { count: user.warning_count })}
                  </Badge>
                )}
                {data.two_fa_enabled && (
                  <Badge variant='outline' className='gap-1 text-emerald-600'>
                    <ShieldCheck className='size-3' />
                    2FA
                  </Badge>
                )}
              </div>
              <p className='text-muted-foreground font-mono text-xs'>
                @{user.username} · #{user.id}
                {user.email ? ` · ${user.email}` : ''}
              </p>
              {user.remark && (
                <p className='text-muted-foreground bg-muted/50 inline-block max-w-full truncate rounded-md px-2 py-1 text-xs'>
                  {user.remark}
                </p>
              )}
            </div>
            <div className='flex shrink-0 flex-col items-end gap-1 text-xs'>
              <span className='text-muted-foreground'>{t('Created At')}</span>
              <span>{user.created_at ? formatTimestamp(user.created_at) : '-'}</span>
              <span className='text-muted-foreground mt-1'>{t('Last Login')}</span>
              <span>
                {user.last_login_at ? formatTimestampRelative(user.last_login_at) : '-'}
              </span>
            </div>
          </div>
        </div>

        {/* Stats strip */}
        <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6'>
          <StatChip
            icon={<Users className='size-5' />}
            label={t('Requests')}
            value={String(user.request_count ?? 0)}
          />
          <StatChip
            icon={<Coins className='size-5' />}
            label={t('Remaining quota')}
            value={formatQuota(user.quota ?? 0)}
          />
          <StatChip
            icon={<Wallet className='size-5' />}
            label={t('Used quota')}
            value={formatQuota(user.used_quota ?? 0)}
          />
          <StatChip
            icon={<UsersRound className='size-5' />}
            label={t('Invited users')}
            value={String(user.aff_count ?? 0)}
          />
          <StatChip
            icon={<Headphones className='size-5' />}
            label={t('Tickets')}
            value={String(data.tickets_count)}
          />
          <StatChip
            icon={<MonitorSmartphone className='size-5' />}
            label={t('Active sessions')}
            value={String(data.active_sessions_count)}
          />
        </div>

        <div className='grid items-start gap-4 xl:grid-cols-2'>
          {/* Account */}
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='text-sm'>
                {t('Account')}
              </CardTitle>
            </CardHeader>
            <CardContent className='pt-0'>
              <dl className='divide-border divide-y'>
                <DetailRow label={t('ID')} value={<span className='font-mono'>{user.id}</span>} />
                <DetailRow label={t('Username')} value={<span className='font-mono'>{user.username}</span>} />
                <DetailRow label={t('Display name')} value={user.display_name || '-'} />
                <DetailRow label={t('Email')} value={user.email || '-'} />
                <DetailRow label={t('Group')} value={<span className='font-mono'>{user.group || 'default'}</span>} />
                <DetailRow
                  label={t('Role')}
                  value={roleConfig ? t(roleConfig.labelKey) : String(user.role)}
                />
                <DetailRow
                  label={t('Created At')}
                  value={user.created_at ? formatTimestamp(user.created_at) : '-'}
                />
                <DetailRow
                  label={t('Last Login')}
                  value={user.last_login_at ? formatTimestamp(user.last_login_at) : '-'}
                />
                <DetailRow
                  label={t('Affiliate code')}
                  value={<span className='font-mono'>{user.aff_code || '-'}</span>}
                />
                <DetailRow
                  label={t('Stripe customer')}
                  value={<span className='font-mono'>{user.stripe_customer || '-'}</span>}
                />
                {user.github_id && <DetailRow label={t('GitHub')} value={<span className='font-mono'>{user.github_id}</span>} />}
                {user.oidc_id && <DetailRow label={t('OIDC')} value={<span className='font-mono'>{user.oidc_id}</span>} />}
                {user.wechat_id && <DetailRow label={t('WeChat')} value={<span className='font-mono'>{user.wechat_id}</span>} />}
                {user.telegram_id && <DetailRow label={t('Telegram')} value={<span className='font-mono'>{user.telegram_id}</span>} />}
                {user.linux_do_id && <DetailRow label={t('Linux.do')} value={<span className='font-mono'>{user.linux_do_id}</span>} />}
                <DetailRow
                  label={t('Deleted')}
                  value={isDeleted ? t('Yes') : t('No')}
                />
              </dl>
            </CardContent>
          </Card>

          {/* Quota & balance */}
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='text-sm'>
                {t('Quota & balance')}
              </CardTitle>
            </CardHeader>
            <CardContent className='pt-0'>
              <dl className='divide-border divide-y'>
                <DetailRow
                  label={t('Remaining quota')}
                  value={<span className='font-semibold'>{formatQuota(user.quota ?? 0)}</span>}
                />
                <DetailRow
                  label={t('Used quota')}
                  value={formatQuota(user.used_quota ?? 0)}
                />
                <DetailRow
                  label={t('Total quota')}
                  value={formatQuota((user.quota ?? 0) + (user.used_quota ?? 0))}
                />
                <DetailRow
                  label={t('Requests')}
                  value={String(user.request_count ?? 0)}
                />
                {requestsBalance !== undefined && (
                  <DetailRow label={t('Requests balance')} value={String(requestsBalance)} />
                )}
                {tokensBalance !== undefined && (
                  <DetailRow label={t('Tokens balance')} value={String(tokensBalance)} />
                )}
                <Separator className='my-2' />
                <DetailRow
                  label={t('Referral balance')}
                  value={
                    <span>
                      {formatQuota(user.referral_quota ?? 0)}
                      <span className='text-muted-foreground'> / {formatQuota(user.referral_display ?? 0)}</span>
                    </span>
                  }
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
                        onClick={() => navigate({ to: '/users/$id', params: { id: String(user.inviter_id) } })}
                        type='button'
                      >
                        #{user.inviter_id}
                      </button>
                    }
                  />
                )}
              </dl>
            </CardContent>
          </Card>

          {/* Security */}
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='text-sm'>
                {t('Security')}
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3 pt-0'>
              <dl className='divide-border divide-y'>
                <DetailRow
                  label={t('Two-factor authentication')}
                  value={
                    data.two_fa_enabled ? (
                      <span className='inline-flex items-center gap-1 font-medium text-emerald-600'>
                        <BadgeCheck className='size-3.5' />
                        {t('Enabled')}
                      </span>
                    ) : (
                      <span className='text-muted-foreground'>{t('Disabled')}</span>
                    )
                  }
                />
                <DetailRow
                  label={t('Active sessions')}
                  value={String(data.active_sessions_count)}
                />
              </dl>
              {data.active_sessions.length > 0 && (
                <div className='rounded-lg border'>
                  <div className='text-muted-foreground border-b bg-muted/40 px-3 py-1.5 text-[11px] font-medium'>
                    {t('Active sessions')}
                  </div>
                  <ul className='divide-y'>
                    {data.active_sessions.map((session) => (
                      <li key={session.sid} className='px-3 py-2 text-xs'>
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <span className='font-mono'>{session.sid.slice(0, 8)}…</span>
                          <span className='text-muted-foreground'>{session.ip || '-'}</span>
                        </div>
                        <div className='mt-0.5 line-clamp-1 font-mono text-[11px] text-muted-foreground'>
                          {session.login_method} · {session.user_agent}
                        </div>
                        <div className='mt-0.5 flex justify-between text-[11px] text-muted-foreground'>
                          <span>{t('Last active')}: {formatTimestampRelative(session.last_active_at)}</span>
                          <span>{t('Expires')}: {formatTimestamp(session.expires_at)}</span>
                        </div>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {data.oauth_bindings.length > 0 && (
                <div className='rounded-lg border'>
                  <div className='text-muted-foreground border-b bg-muted/40 px-3 py-1.5 text-[11px] font-medium'>
                    {t('OAuth bindings')}
                  </div>
                  <ul className='divide-y'>
                    {data.oauth_bindings.map((binding) => (
                      <li
                        key={binding.id}
                        className='flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs'
                      >
                        <span className='font-mono'>{t('Provider')} #{binding.provider_id}</span>
                        <span className='max-w-[45%] truncate font-mono text-[11px]'>
                          {binding.provider_user_id}
                        </span>
                        <span className='text-muted-foreground text-[11px]'>
                          {binding.created_at ? formatTimestamp(Date.parse(binding.created_at) / 1000) : '-'}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </CardContent>
          </Card>

          {/* Subscriptions */}
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='text-sm'>
                {t('Subscriptions')}
              </CardTitle>
            </CardHeader>
            <CardContent className='pt-0'>
              {data.subscriptions.length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t('This user has no subscriptions.')}
                </p>
              ) : (
                <ul className='space-y-2'>
                  {data.subscriptions.map((entry) => {
                    const sub = entry.subscription
                    const used = sub.amount_total > 0 ? Math.round((sub.amount_used / sub.amount_total) * 100) : 0
                    return (
                      <li key={sub.id} className='rounded-lg border p-3 text-xs'>
                        <div className='flex flex-wrap items-center justify-between gap-2'>
                          <span className='font-medium'>
                            {t('Plan')} #{sub.plan_id}
                          </span>
                          <Badge
                            variant={sub.status === 'active' ? 'outline' : 'secondary'}
                            className={cn(sub.status === 'active' && 'text-emerald-600')}
                          >
                            {sub.status}
                          </Badge>
                        </div>
                        <div className='mt-2 grid grid-cols-2 gap-2 text-muted-foreground sm:grid-cols-4'>
                          <div>
                            <div className='text-[10px] uppercase'>{t('Quota')}</div>
                            <div className='text-foreground font-mono'>{used}%</div>
                          </div>
                          <div>
                            <div className='text-[10px] uppercase'>{t('Source')}</div>
                            <div className='text-foreground font-mono'>{sub.source}</div>
                          </div>
                          <div>
                            <div className='text-[10px] uppercase'>{t('Starts')}</div>
                            <div className='text-foreground font-mono'>{formatTimestamp(sub.start_time)}</div>
                          </div>
                          <div>
                            <div className='text-[10px] uppercase'>{t('Ends')}</div>
                            <div className='text-foreground font-mono'>{formatTimestamp(sub.end_time)}</div>
                          </div>
                        </div>
                      </li>
                    )
                  })}
                </ul>
              )}
            </CardContent>
          </Card>
        </div>

        {/* Admin permissions */}
        {user.admin_permissions && Object.keys(user.admin_permissions).length > 0 && (
          <Card>
            <CardHeader className='pb-3'>
              <CardTitle className='text-sm'>
                {t('Admin permissions')}
              </CardTitle>
            </CardHeader>
            <CardContent className='pt-0'>
              <div className='flex flex-wrap gap-1.5'>
                {Object.entries(user.admin_permissions).flatMap(([resource, actions]) =>
                  Object.entries(actions)
                    .filter(([, granted]) => granted)
                    .map(([action]) => (
                      <Badge key={`${resource}:${action}`} variant='secondary' className='font-mono text-[10px]'>
                        {resource}:{action}
                      </Badge>
                    ))
                )}
              </div>
            </CardContent>
          </Card>
        )}

        {/* Fine-Tuned Models */}
        <Card>
          <CardHeader className='flex-row items-center justify-between gap-2 pb-3'>
            <CardTitle className='text-sm'>
              {t('Fine-Tuned Models')}
            </CardTitle>
            <span className='text-muted-foreground text-xs tabular-nums'>
              {fineTuningJobs.length}
            </span>
          </CardHeader>
          <CardContent className='pt-0'>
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
                      <TableHead className='text-right'>{t('Estimated Cost')}</TableHead>
                      <TableHead className='text-right'>{t('Actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {fineTuningJobs.map((job) => (
                      <TableRow key={job.job_id}>
                        <TableCell className='font-mono text-xs font-medium'>
                          <div className='max-w-[240px] truncate' title={job.fine_tuned_model}>
                            {job.fine_tuned_model || job.job_id}
                          </div>
                          <div className='text-muted-foreground text-[11px]'>
                            {job.job_id} · {formatTimestamp(job.created_at)}
                          </div>
                        </TableCell>
                        <TableCell className='max-w-[180px] truncate text-xs' title={job.model}>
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
                              job.status === 'succeeded'
                                ? 'default'
                                : job.status === 'failed'
                                  ? 'destructive'
                                  : 'secondary'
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
                            {job.status === 'succeeded' && job.has_model_file && (
                              <Button
                                variant='ghost'
                                size='icon'
                                title={t('Download (.zip)')}
                                onClick={() => void handleDownloadFtModel(job.job_id)}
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
          </CardContent>
        </Card>

        {/* Moderation & Warnings History */}
        {!isDeleted && user.role < USER_ROLE.ROOT && (
          <Card>
            <CardHeader className='flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between'>
              <CardTitle className='flex items-center gap-2 text-sm'>
                <AlertTriangle className='h-4 w-4 text-amber-500' />
                {t('Moderation & Warnings')} ({data.warnings_total ?? user.warning_count ?? 0})
              </CardTitle>
              <div className='flex flex-wrap items-center gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => setGovMode('warn')}
                >
                  <AlertTriangle className='mr-1.5 h-3.5 w-3.5 text-amber-500' />
                  {t('Send Warning')}
                </Button>
                {user.status === USER_STATUS.SUSPENDED ? (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => void handleLiftRestriction('unsuspend')}
                  >
                    <CheckCircle2 className='mr-1.5 h-3.5 w-3.5 text-emerald-600' />
                    {t('Unsuspend')}
                  </Button>
                ) : (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => setGovMode('suspend')}
                  >
                    <Clock className='mr-1.5 h-3.5 w-3.5 text-amber-600' />
                    {t('Suspend')}
                  </Button>
                )}
                {user.status === USER_STATUS.BANNED ? (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => void handleLiftRestriction('unban')}
                  >
                    <CheckCircle2 className='mr-1.5 h-3.5 w-3.5 text-emerald-600' />
                    {t('Unban')}
                  </Button>
                ) : (
                  <Button
                    size='sm'
                    variant='destructive'
                    onClick={() => setGovMode('ban')}
                  >
                    <Ban className='mr-1.5 h-3.5 w-3.5' />
                    {t('Ban')}
                  </Button>
                )}
              </div>
            </CardHeader>
            <CardContent className='space-y-3 pt-0'>
              {(user.status === USER_STATUS.BANNED || user.status === USER_STATUS.SUSPENDED) && (
                <div className='rounded-lg border border-red-500/30 bg-red-500/10 p-3 text-xs'>
                  <div className='font-semibold text-red-700 dark:text-red-400'>
                    {user.status === USER_STATUS.BANNED
                      ? t('Active Ban')
                      : t('Active Suspension')}
                    {((user.status === USER_STATUS.BANNED ? user.ban_until : user.suspended_until) ?? 0) > 0
                      ? ` · ${t('Until')} ${formatTimestamp((user.status === USER_STATUS.BANNED ? user.ban_until : user.suspended_until) ?? 0)}`
                      : ` · ${t('Permanent / Indefinite')}`}
                  </div>
                  <p className='text-foreground mt-1 whitespace-pre-wrap'>
                    {(user.status === USER_STATUS.BANNED ? user.ban_reason : user.suspend_reason) || '-'}
                  </p>
                </div>
              )}

              {(data.warnings ?? []).length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t('No warnings recorded for this account.')}
                </p>
              ) : (
                <div className='space-y-2'>
                  {(data.warnings ?? []).map((w) => (
                    <div
                      key={w.id}
                      className='bg-muted/25 flex flex-col gap-1 rounded-lg border px-3 py-2 text-xs sm:flex-row sm:items-center sm:justify-between'
                    >
                      <div className='space-y-0.5'>
                        <div className='font-medium'>{w.reason}</div>
                        <div className='text-muted-foreground text-[11px]'>
                          {t('Issued by')} {w.admin_name || `#${w.admin_id}`}
                        </div>
                      </div>
                      <span className='text-muted-foreground shrink-0 font-mono text-[11px]'>
                        {formatTimestamp(w.created_at)}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        )}

        {/* Paginated usage logs */}
        <Card>
          <CardHeader className='flex flex-col gap-2 pb-3 sm:flex-row sm:items-center sm:justify-between'>
            <CardTitle className='text-sm'>
              {t('Usage Logs')}
            </CardTitle>
            <div className='flex items-center gap-2'>
              <span className='text-muted-foreground text-xs tabular-nums'>
                {t('Total {{total}} records', {
                  total: logsPageQuery.data?.total ?? data.recent_logs_total,
                })}
              </span>
              <Select
                value={String(logsPageSize)}
                onValueChange={(v) => {
                  const nextSize = Number(v) || 15
                  setLogsPageSize(nextSize)
                  setLogsPage(1)
                }}
              >
                <SelectTrigger className='h-7 w-24 text-xs'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='15'>15 / {t('page')}</SelectItem>
                  <SelectItem value='25'>25 / {t('page')}</SelectItem>
                  <SelectItem value='50'>50 / {t('page')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </CardHeader>
          <CardContent className='space-y-3 pt-0'>
            {logsPageQuery.isLoading ? (
              <div className='flex justify-center py-6'>
                <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
              </div>
            ) : (logsPageQuery.data?.items ?? data.recent_logs).length === 0 ? (
              <p className='text-muted-foreground text-sm'>{t('No usage logs yet.')}</p>
            ) : (
              <>
                <div className='overflow-x-auto'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('Time')}</TableHead>
                        <TableHead>{t('Type')}</TableHead>
                        <TableHead>{t('Model')}</TableHead>
                        <TableHead>{t('Channel')}</TableHead>
                        <TableHead className='text-right'>{t('Quota')}</TableHead>
                        <TableHead className='text-right'>{t('Tokens')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(logsPageQuery.data?.items ?? data.recent_logs).map((log) => (
                        <TableRow key={log.id}>
                          <TableCell className='text-xs whitespace-nowrap'>
                            {formatTimestamp(log.created_at)}
                          </TableCell>
                          <TableCell>
                            <Badge variant='outline' className='text-[10px]'>
                              {LOG_TYPE_LABEL[log.type] ?? LOG_TYPE_ENUM.UNKNOWN}
                            </Badge>
                          </TableCell>
                          <TableCell className='max-w-[180px] truncate font-mono text-xs' title={log.model_name}>
                            {log.model_name || '-'}
                          </TableCell>
                          <TableCell className='max-w-[140px] truncate font-mono text-xs'>
                            {log.channel_name || log.token_name || '-'}
                          </TableCell>
                          <TableCell className='text-right font-mono text-xs'>
                            {formatQuota(log.quota)}
                          </TableCell>
                          <TableCell className='text-right font-mono text-xs'>
                            {(log.prompt_tokens ?? 0) + (log.completion_tokens ?? 0)}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
                {(() => {
                  const total = logsPageQuery.data?.total ?? data.recent_logs_total
                  const totalPages = Math.max(1, Math.ceil(total / logsPageSize))
                  return (
                    <div className='flex items-center justify-between pt-1 text-xs'>
                      <span className='text-muted-foreground'>
                        {t('Page {{page}} of {{total}}', {
                          page: logsPage,
                          total: totalPages,
                        })}
                      </span>
                      <div className='flex items-center gap-2'>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={logsPage <= 1 || logsPageQuery.isFetching}
                          onClick={() => setLogsPage((p) => Math.max(1, p - 1))}
                        >
                          {t('Previous')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          disabled={logsPage >= totalPages || logsPageQuery.isFetching}
                          onClick={() => setLogsPage((p) => Math.min(totalPages, p + 1))}
                        >
                          {t('Next')}
                        </Button>
                      </div>
                    </div>
                  )
                })()}
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <UserApiKeysCard userId={user.id} />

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
          <pre className='h-96 overflow-y-auto rounded-lg border bg-zinc-950 p-3.5 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words text-zinc-100'>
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
