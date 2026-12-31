export type VerifiedPaymentProviderID =
  | 'paygate'
  | 'nowpayments'
  | 'epayvista'
  | 'cryptonow'
export type LegacyPaymentProviderID =
  | 'stripe'
  | 'crypto'
  | `epay:${string}`
  | 'paytr'
  | 'paypal'
  | 'shopify'
  | 'shopier'
  | 'iyzico'
  | 'waffo'
  | 'waffo_pancake'
  | `creem:${string}`
  | 'direct_link'
  | `direct:${string}`
export type PaymentProviderID =
  | VerifiedPaymentProviderID
  | LegacyPaymentProviderID
export type PaymentPurpose = 'wallet_topup' | 'model_donation'

export const paymentProviderNames: Record<VerifiedPaymentProviderID, string> = {
  paygate: 'PayGate.to',
  nowpayments: 'NOWPayments',
  epayvista: 'ePayVista',
  cryptonow: 'CryptoNow',
}

export function paymentProviderLabel(providerID: string): string {
  if (providerID in paymentProviderNames) {
    return paymentProviderNames[providerID as VerifiedPaymentProviderID]
  }
  if (providerID === 'stripe') return 'Stripe'
  if (providerID === 'crypto') return 'Crypto'
  if (providerID.startsWith('creem:')) return 'Creem'
  if (providerID.startsWith('direct:')) {
    return `Direct Link · ${providerID.slice(7)}`
  }
  const gateways: Record<string, string> = {
    paytr: 'PayTR',
    paypal: 'PayPal',
    shopify: 'Shopify',
    shopier: 'Shopier',
    iyzico: 'iyzico',
    waffo: 'Waffo',
    waffo_pancake: 'Waffo Pancake',
    direct_link: 'Direct Link',
  }
  if (Object.hasOwn(gateways, providerID)) return gateways[providerID]
  if (providerID.startsWith('epay:')) {
    return `EPay · ${providerID.slice('epay:'.length)}`
  }
  return providerID
}

export interface PaymentProvider {
  checkout_url?: string
  id: PaymentProviderID
  name: string
  environment: 'production' | 'sandbox'
  currency: 'USD'
  pay_currency: string
  network: string
  minimum_usd: string
  maximum_usd: string
  available: boolean
}

export interface PaymentOrder {
  id: string
  provider: PaymentProviderID
  purpose: PaymentPurpose
  model_id: number
  environment: 'production' | 'sandbox'
  amount_usd: string
  status: string
  provider_status: string
  pay_currency: string
  network: string
  pay_amount: string
  pay_address: string
  pay_extra_id?: string
  checkout_url?: string
  checkout_params?: Record<string, string>
  received_usd: string
  accounted_usd: string
  review_required: boolean
}

export interface PaymentOrderInput {
  provider: PaymentProviderID
  purpose: PaymentPurpose
  model_id: number
  amount_usd: string
  request_id: string
}

export interface ModelDonationValue {
  enabled: boolean
  providers: PaymentProviderID[]
}

export interface ModelDonationInfo {
  model_id: number
  enabled: boolean
  providers: PaymentProvider[]
}

export interface PaymentGatewayProfile {
  api_key: string
  callback_secret: string
  api_key_set?: boolean
  callback_secret_set?: boolean
  clear_credentials?: boolean
  callback_origin: string
  api_origin: string
  checkout_origin: string
  payout_address: string
  pay_currency: string
  outcome_currency: string
  network: string
  paygate_provider: string
  test_case: string
}

export interface PaymentGatewayConfig {
  provider: VerifiedPaymentProviderID
  enabled: boolean
  sandbox: boolean
  minimum_usd: string
  maximum_usd: string
  production: PaymentGatewayProfile
  test: PaymentGatewayProfile
}
