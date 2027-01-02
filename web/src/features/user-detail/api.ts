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
import type { RateLimitStatus } from '@/components/group-rate-limit-card'
import { api } from '@/lib/api'

import type { ApiKey } from '../keys/types'

export interface UserDetailLog {
  id: number
  created_at: number
  type: number
  content: string
  model_name?: string
  token_name?: string
  channel_name?: string
  quota: number
  prompt_tokens?: number
  completion_tokens?: number
  use_time?: number
  is_stream?: boolean
  group?: string
  ip?: string
}

export interface UserDetailSession {
  sid: string
  user_id: number
  status: string
  login_method: string
  ip: string
  user_agent: string
  created_at: number
  last_active_at: number
  expires_at: number
}

export interface UserDetailOAuthBinding {
  id: number
  provider_id: number
  provider_user_id: string
  created_at: string
}

export interface UserDetailSubscription {
  id: number
  plan_id: number
  amount_total: number
  amount_used: number
  start_time: number
  end_time: number
  status: string
  source: string
  upgrade_group: string
  next_reset_time: number
}

export interface UserDetailSubscriptionSummary {
  subscription: UserDetailSubscription
}

export interface UserDetailFineTuningJob {
  id: number
  job_id: string
  user_id: number
  model: string
  fine_tuned_model: string
  training_file: string
  status: string
  progress?: number
  trained_tokens: number
  error?: string
  gpu?: string
  method?: string
  task_type?: string
  ram_tier?: string
  duration_seconds: number
  dataset_bytes?: number
  estimated_cost_usd: number
  billed_quota?: number
  has_model_file?: boolean
  created_at: number
  finished_at: number
  expires_at?: number
  files_purged_at?: number
}

export interface UserDetailPayload {
  user: Record<string, unknown> & {
    id: number
    username: string
    display_name: string
    email?: string
    role: number
    status: number
    group?: string
    quota?: number
    used_quota?: number
    request_count?: number
    aff_code?: string
    aff_count?: number
    aff_quota?: number
    aff_history_quota?: number
    inviter_id?: number
    referral_quota?: number
    referral_display?: number
    referral_used_display?: number
    requests_balance?: number
    tokens_balance?: number
    created_at?: number
    last_login_at?: number
    remark?: string
    stripe_customer?: string
    admin_permissions?: Record<string, Record<string, boolean>>
    github_id?: string
    oidc_id?: string
    wechat_id?: string
    telegram_id?: string
    linux_do_id?: string
    ban_reason?: string
    ban_until?: number
    banned_at?: number
    suspend_reason?: string
    suspended_until?: number
    suspended_at?: number
    warning_count?: number
    DeletedAt?: string | { Time?: string } | null
    [key: string]: unknown
  }
  last_known_ip?: string
  recent_logs: UserDetailLog[]
  recent_logs_total: number
  active_sessions: UserDetailSession[]
  active_sessions_count: number
  two_fa_enabled: boolean
  oauth_bindings: UserDetailOAuthBinding[]
  subscriptions: UserDetailSubscriptionSummary[]
  tickets_count: number
  fine_tuning_jobs?: UserDetailFineTuningJob[]
  warnings?: UserDetailWarning[]
  warnings_total?: number
  rate_limit?: RateLimitStatus | null
  server_time: number
}

export interface UserDetailWarning {
  id: number
  user_id: number
  admin_id: number
  admin_name: string
  reason: string
  created_at: number
}

export interface UserDetailResponse {
  success: boolean
  message?: string
  data?: UserDetailPayload
}

export interface UserDetailLogsPageResponse {
  success: boolean
  message?: string
  data?: {
    items: UserDetailLog[]
    total: number
    page: number
    page_size: number
  }
}

export async function getUserDetail(id: number): Promise<UserDetailResponse> {
  const res = await api.get<UserDetailResponse>(`/api/user/${id}/detail`)
  return res.data
}

export interface UserDetailToken extends ApiKey {
  id: number
  user_id: number
  masked_key: string
  status: number
  name: string
  created_time: number
  accessed_time: number
  expired_time: number
  remain_quota: number
  used_quota: number
  unlimited_quota: boolean
  group: string
  model_limits_enabled: boolean
  model_limits: string
}

export async function getUserDetailLogs(
  id: number,
  page: number,
  pageSize: number
): Promise<UserDetailLogsPageResponse> {
  const res = await api.get<UserDetailLogsPageResponse>(
    `/api/user/${id}/logs`,
    {
      params: { p: page, page_size: pageSize },
    }
  )
  return res.data
}

export async function getUserDetailTokens(
  userId: number
): Promise<{ success: boolean; message?: string; data?: UserDetailToken[] }> {
  const res = await api.get(`/api/user/${userId}/tokens`)
  return res.data
}

export async function updateUserDetailToken(
  userId: number,
  tokenId: number,
  payload: {
    name?: string
    status?: number
    remain_quota?: number
    unlimited_quota?: boolean
    expired_time?: number
    group?: string
  }
): Promise<{ success: boolean; message?: string; data?: UserDetailToken }> {
  const res = await api.put(`/api/user/${userId}/tokens/${tokenId}`, payload)
  return res.data
}

export async function deleteUserDetailToken(
  userId: number,
  tokenId: number
): Promise<{ success: boolean; message?: string }> {
  const res = await api.delete(`/api/user/${userId}/tokens/${tokenId}`)
  return res.data
}
