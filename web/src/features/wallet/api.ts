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
import { api } from '@/lib/api'

import type {
  RedemptionRequest,
  PaymentRequest,
  AmountRequest,
  AffiliateTransferRequest,
  ApiResponse,
  TopupInfoResponse,
  RedemptionResponse,
  AmountResponse,
  PaymentResponse,
  StripePaymentResponse,
  AffiliateCodeResponse,
  AffiliateTransferResponse,
  ReferralSummary,
  ReferralInviteesPage,
  BillingHistoryResponse,
  CompleteOrderRequest,
  CreemPaymentRequest,
  CreemPaymentResponse,
  WaffoPaymentRequest,
  WaffoPaymentResponse,
  WaffoPancakePaymentRequest,
  WaffoPancakePaymentResponse,
} from './types'

// ============================================================================
// Wallet API Functions
// ============================================================================

/**
 * Check if API response is successful
 */
export function isApiSuccess(response: ApiResponse): boolean {
  return response.success === true || response.message === 'success'
}

/**
 * Get topup configuration info
 */
export async function getTopupInfo(): Promise<TopupInfoResponse> {
  const res = await api.get('/api/user/topup/info')
  return res.data
}

/**
 * Redeem a topup code
 */
export async function redeemTopupCode(
  request: RedemptionRequest
): Promise<RedemptionResponse> {
  const res = await api.post('/api/user/topup', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for regular payment
 */
export async function calculateAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for Stripe payment
 */
export async function calculateStripeAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/stripe/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for Waffo payment
 */
export async function calculateWaffoAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/waffo/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request regular or gateway payment
 */
export async function requestPayment(
  request: PaymentRequest
): Promise<PaymentResponse> {
  let endpoint = '/api/user/pay'
  if (request.payment_method === 'shopier') {
    endpoint = '/api/user/shopier/pay'
  } else if (request.payment_method === 'paytr') {
    endpoint = '/api/user/paytr/pay'
  } else if (request.payment_method === 'paypal') {
    endpoint = '/api/user/paypal/pay'
  } else if (request.payment_method === 'iyzico') {
    endpoint = '/api/user/iyzico/pay'
  } else if (request.payment_method === 'shopify') {
    endpoint = '/api/user/shopify/pay'
  }

  const res = await api.post(endpoint, request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return {
    ...res.data,
    url: res.data.url || (res as unknown as { url?: string }).url,
  }
}

/**
 * Update user's billing cascade priority
 */
export async function updateBillingPriority(
  priority: string[]
): Promise<ApiResponse<string[]>> {
  const res = await api.post('/api/user/billing_priority', { priority })
  return res.data
}

/**
 * Get billing pool status and enabled types
 */
export async function getBillingPoolInfo(): Promise<
  ApiResponse<{
    billing_preference?: string
    billing_priority?: string[]
    enabled_billing_types?: {
      requests?: boolean
      tokens?: boolean
      subscription?: boolean
      wallet?: boolean
    }
  }>
> {
  const res = await api.get('/api/subscription/self')
  return res.data
}

/**
 * Request Stripe payment
 */
export async function requestStripePayment(
  request: PaymentRequest
): Promise<StripePaymentResponse> {
  const res = await api.post('/api/user/stripe/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Creem payment
 */
export async function requestCreemPayment(
  request: CreemPaymentRequest
): Promise<CreemPaymentResponse> {
  const res = await api.post('/api/user/creem/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Waffo payment
 */
export async function requestWaffoPayment(
  request: WaffoPaymentRequest
): Promise<WaffoPaymentResponse> {
  const res = await api.post('/api/user/waffo/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for Waffo Pancake payment
 */
export async function calculateWaffoPancakeAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/waffo-pancake/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Waffo Pancake payment
 */
export async function requestWaffoPancakePayment(
  request: WaffoPancakePaymentRequest
): Promise<WaffoPancakePaymentResponse> {
  const res = await api.post('/api/user/waffo-pancake/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Get affiliate code
 */
export async function getAffiliateCode(): Promise<AffiliateCodeResponse> {
  const res = await api.get('/api/user/aff')
  return res.data
}

export async function getReferralSummary(): Promise<ReferralSummary> {
  const res = await api.get<ApiResponse<ReferralSummary>>(
    '/api/user/self/referrals'
  )
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Referral details could not be loaded.')
  }
  return res.data.data
}

export async function getReferralInvitees(
  page: number,
  pageSize: number
): Promise<ReferralInviteesPage> {
  const params = new URLSearchParams({
    p: String(page),
    page_size: String(pageSize),
  })
  const res = await api.get<ApiResponse<ReferralInviteesPage>>(
    `/api/user/self/referrals/invitees?${params}`
  )
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Invited users could not be loaded.')
  }
  return res.data.data
}

/**
 * Transfer affiliate quota to balance
 */
export async function transferAffiliateQuota(
  request: AffiliateTransferRequest
): Promise<AffiliateTransferResponse> {
  const res = await api.post('/api/user/aff_transfer', request)
  return res.data
}

/**
 * Get billing history for current user
 */
export async function getUserBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup/self?${params.toString()}`)
  return res.data
}

/**
 * Get billing history for all users (admin only)
 */
export async function getAllBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup?${params.toString()}`)
  return res.data
}

/**
 * Remove pending/failed/expired billing records older than three days.
 * Admins clean every user's stale rows; other users only their own.
 */
export async function cleanupStaleBillingHistory(
  isAdmin: boolean
): Promise<ApiResponse<{ deleted: number }>> {
  const url = isAdmin ? '/api/user/topup/stale' : '/api/user/topup/self/stale'
  const res = await api.delete<ApiResponse<{ deleted: number }>>(url)
  return res.data
}

/**
 * Complete a pending order (admin only)
 */
export async function completeOrder(
  request: CompleteOrderRequest
): Promise<ApiResponse> {
  const res = await api.post('/api/user/topup/complete', request)
  return res.data
}

export interface UserBalancePackage {
  id: number
  name: string
  type: number
  initial_amount: number
  remaining_amount: number
  model_filter_mode: string
  models: string
  expired_at: number
  created_at: number
}

export async function getUserBalancePackages(): Promise<
  ApiResponse<UserBalancePackage[]>
> {
  const res = await api.get('/api/user/balance-packages')
  return res.data
}

export interface CryptoDepositItem {
  id: number
  user_id: number
  username: string
  network: string
  address: string
  amount: number
  quota: number
  reference_code: string
  trade_no: string
  tx_hash: string
  sender_address: string
  status: 'pending' | 'approved' | 'rejected'
  reject_reason?: string
  create_time: number
  complete_time: number
}

export async function createCryptoDeposit(data: {
  amount: number
  amount_usd?: string
  network?: string
  wallet_id?: string
  purpose?: 'wallet_topup' | 'model_donation'
  model_id?: number
  request_id?: string
}): Promise<
  ApiResponse<{
    id: number
    reference_code: string
    trade_no: string
    network: string
    address: string
    amount: number
    quota: number
    qr_code?: string
    instructions?: string
  }>
> {
  const res = await api.post(
    data.purpose === 'model_donation'
      ? '/api/payments/crypto'
      : '/api/user/crypto/deposit',
    data
  )
  return res.data
}

export async function submitCryptoTxHash(data: {
  id: number
  tx_hash: string
  sender_address?: string
  purpose?: 'model_donation'
}): Promise<ApiResponse<CryptoDepositItem>> {
  const res = await api.post(
    data.purpose === 'model_donation'
      ? '/api/payments/crypto/submit'
      : '/api/user/crypto/deposit/submit-tx',
    data
  )
  return res.data
}

export async function getUserCryptoDeposits(
  page: number = 0,
  pageSize: number = 10,
  purpose?: 'wallet_topup' | 'model_donation'
): Promise<ApiResponse<{ items: CryptoDepositItem[]; total: number }>> {
  const purposeQuery = purpose ? `&purpose=${encodeURIComponent(purpose)}` : ''
  const res = await api.get(
    purpose === 'model_donation'
      ? '/api/payments/crypto'
      : `/api/user/crypto/deposits?p=${page}&page_size=${pageSize}${purposeQuery}`
  )
  return res.data
}

export async function getAdminCryptoDeposits(
  page: number = 0,
  pageSize: number = 20,
  status?: string,
  keyword?: string
): Promise<ApiResponse<{ items: CryptoDepositItem[]; total: number }>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (status) params.append('status', status)
  if (keyword) params.append('keyword', keyword)
  const res = await api.get(`/api/admin/crypto/deposits?${params.toString()}`)
  return res.data
}

export async function approveCryptoDeposit(
  id: number
): Promise<ApiResponse<CryptoDepositItem>> {
  const res = await api.post(`/api/admin/crypto/deposit/${id}/approve`)
  return res.data
}

export async function rejectCryptoDeposit(
  id: number,
  reason: string
): Promise<ApiResponse<CryptoDepositItem>> {
  const res = await api.post(`/api/admin/crypto/deposit/${id}/reject`, {
    reason,
  })
  return res.data
}
