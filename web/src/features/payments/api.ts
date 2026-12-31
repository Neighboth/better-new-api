import { isAxiosError } from 'axios'

import { api } from '@/lib/api'

import type {
  ModelDonationInfo,
  ModelDonationValue,
  PaymentGatewayConfig,
  PaymentOrder,
  PaymentOrderInput,
  PaymentProvider,
  PaymentPurpose,
} from './types'

interface PaymentResponse<T> {
  success: boolean
  data: T
}

export class PaymentRequestError extends Error {
  constructor(public readonly uncertain = false) {
    super('Payment request could not be completed')
  }
}

async function paymentGet<T>(path: string): Promise<T> {
  const response = await api.get<PaymentResponse<T>>(path, {
    skipErrorHandler: true,
  })
  if (!response.data.success) throw new PaymentRequestError()
  return response.data.data
}

export const getPaymentProviders = (
  purpose?: PaymentPurpose
): Promise<PaymentProvider[]> =>
  paymentGet(
    `/api/payments/providers${purpose ? `?purpose=${encodeURIComponent(purpose)}` : ''}`
  )

export const getPaymentGatewayConfigs = (): Promise<PaymentGatewayConfig[]> =>
  paymentGet('/api/payments/config')

export const getPaymentOrder = (id: string): Promise<PaymentOrder> =>
  paymentGet(`/api/payments/orders/${encodeURIComponent(id)}`)

export const getPaymentOrderByRequest = (id: string): Promise<PaymentOrder> =>
  paymentGet(`/api/payments/requests/${encodeURIComponent(id)}`)

export const getModelDonationInfo = (id: number): Promise<ModelDonationInfo> =>
  paymentGet(`/api/payments/models/${id}`)

export const getModelDonationSettings = (
  id: number
): Promise<ModelDonationValue> =>
  paymentGet(`/api/payments/models/${id}/settings`)

export async function saveModelDonationSettings(
  id: number,
  value: ModelDonationValue
): Promise<void> {
  const response = await api.put<PaymentResponse<null>>(
    `/api/payments/models/${id}/settings`,
    value,
    { skipErrorHandler: true }
  )
  if (!response.data.success) throw new PaymentRequestError()
}

export async function savePaymentGatewayConfig(
  value: PaymentGatewayConfig
): Promise<void> {
  const response = await api.put<PaymentResponse<null>>(
    `/api/payments/config/${value.provider}`,
    value,
    { skipErrorHandler: true }
  )
  if (!response.data.success) throw new PaymentRequestError()
}

export async function createPaymentOrder(
  input: PaymentOrderInput
): Promise<PaymentOrder> {
  try {
    const response = await api.post<PaymentResponse<PaymentOrder>>(
      '/api/payments/orders',
      input,
      { skipErrorHandler: true }
    )
    if (!response.data.success || !response.data.data?.id) {
      throw new PaymentRequestError(true)
    }
    return response.data.data
  } catch (error) {
    if (error instanceof PaymentRequestError) throw error
    const status = isAxiosError(error) ? error.response?.status : undefined
    throw new PaymentRequestError(status === undefined || status >= 500)
  }
}
