import { QueryClient } from '@tanstack/react-query'

import type { PaymentOrder, PaymentProvider } from '../types'

export const provider: PaymentProvider = {
  id: 'stripe',
  name: 'Stripe',
  environment: 'production',
  currency: 'USD',
  pay_currency: 'USD',
  network: '',
  minimum_usd: '10.00',
  maximum_usd: '100.00',
  available: true,
}
export const cryptoProvider: PaymentProvider = {
  ...provider,
  id: 'crypto',
  name: 'Crypto',
  pay_currency: 'USDT',
  network: 'TRON',
  minimum_usd: '20.00',
}
export const paymentOrder: PaymentOrder = {
  id: '860bffdc-a76a-42df-b7db-6f7f38687f84',
  provider: 'stripe',
  purpose: 'model_donation',
  model_id: 42,
  environment: 'production',
  amount_usd: '10.00',
  status: 'pending',
  provider_status: 'PENDING',
  pay_currency: 'USD',
  network: '',
  pay_amount: '10',
  pay_address: '',
  checkout_url: 'https://pay.stripe.com/pay/fixture',
  received_usd: '0',
  accounted_usd: '0',
  review_required: false,
}
export function paymentTestClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false, gcTime: 0 },
    },
  })
}
