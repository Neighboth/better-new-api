import { QueryClient } from '@tanstack/react-query'

import type {
  PaymentGatewayConfig,
  PaymentGatewayProfile,
  PaymentOrder,
  PaymentProvider,
} from '../types'

export const provider: PaymentProvider = {
  id: 'epayvista',
  name: 'ePayVista',
  environment: 'production',
  currency: 'USD',
  pay_currency: 'USDC',
  network: 'polygon',
  minimum_usd: '10.00',
  maximum_usd: '100.00',
  available: true,
}
export const cryptoProvider: PaymentProvider = {
  ...provider,
  id: 'nowpayments',
  name: 'NOWPayments',
  pay_currency: 'usdttrc20',
  network: 'trx',
  minimum_usd: '20.00',
}
export const paymentOrder: PaymentOrder = {
  id: '860bffdc-a76a-42df-b7db-6f7f38687f84',
  provider: 'epayvista',
  purpose: 'model_donation',
  model_id: 42,
  environment: 'production',
  amount_usd: '10.00',
  status: 'pending',
  provider_status: 'PENDING',
  pay_currency: 'USDC',
  network: 'polygon',
  pay_amount: '10',
  pay_address: '',
  checkout_url: 'https://pay.epayvista.com/pay/fixture',
  received_usd: '0',
  accounted_usd: '0',
  review_required: false,
}
const profile: PaymentGatewayProfile = {
  api_key: '',
  callback_secret: '',
  api_key_set: true,
  callback_secret_set: true,
  callback_origin: 'https://merchant.example',
  api_origin: '',
  checkout_origin: '',
  payout_address: '',
  pay_currency: 'usdttrc20',
  outcome_currency: 'usdttrc20',
  network: '',
  paygate_provider: '',
  test_case: '',
}
export const gatewayConfig: PaymentGatewayConfig = {
  provider: 'nowpayments',
  enabled: true,
  sandbox: false,
  minimum_usd: '10.00',
  maximum_usd: '100.00',
  production: { ...profile },
  test: {
    ...profile,
    callback_origin: 'https://sandbox-merchant.example',
    test_case: 'success',
  },
}

export function paymentTestClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0 },
      mutations: { retry: false, gcTime: 0 },
    },
  })
}
