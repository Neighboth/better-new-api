import { z } from 'zod'

import type { PaymentProvider, PaymentProviderID } from '../types'

export function paymentCents(value: string): bigint | null {
  if (!/^(0|[1-9][0-9]{0,6})(\.[0-9]{1,2})?$/.test(value)) return null
  const [whole, fraction = ''] = value.split('.')
  const cents = BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0'))
  return cents > 0n && cents <= 100000000n ? cents : null
}

export function validProviderAmount(
  amount: string,
  provider: PaymentProvider | undefined
): boolean {
  if (!provider?.available || provider.currency !== 'USD') return false
  const cents = paymentCents(amount)
  const minimum = paymentCents(provider.minimum_usd)
  const maximum = paymentCents(provider.maximum_usd)
  return (
    cents !== null &&
    minimum !== null &&
    maximum !== null &&
    cents >= minimum &&
    cents <= maximum
  )
}

export function paymentFormSchema(providers: PaymentProvider[]) {
  return z
    .object({
      provider: z.custom<PaymentProviderID>(
        (id) => typeof id === 'string' && providers.some((p) => p.id === id)
      ),
      amount: z.string(),
    })
    .refine(
      (value) =>
        validProviderAmount(
          value.amount,
          providers.find((provider) => provider.id === value.provider)
        ),
      {
        path: ['amount'],
        message: 'Enter an exact USD amount within the provider limits',
      }
    )
}

export function safePaymentCheckout(
  value: string | undefined,
  provider?: PaymentProviderID
): string | undefined {
  if (!value) return undefined
  try {
    const url = new URL(value)
    const pancake =
      provider === 'waffo_pancake' && /^#token=[^\s#]+$/.test(url.hash)
    if (
      url.protocol !== 'https:' ||
      url.username ||
      url.password ||
      (url.hash && !pancake)
    ) {
      return undefined
    }
    if (
      provider === 'shopier' &&
      url.href !== 'https://www.shopier.com/ShowProduct/api_pay4.php'
    ) {
      return undefined
    }
    return url.href
  } catch {
    return undefined
  }
}

export function isTerminalPayment(status: string): boolean {
  return [
    'paid',
    'failed',
    'expired',
    'EXPIRED',
    'cancelled',
    'refund_review',
    'creation_unknown',
  ].includes(status)
}
