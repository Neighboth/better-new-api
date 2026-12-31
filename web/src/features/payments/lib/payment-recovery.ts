import type { PaymentPurpose } from '../types'

// Only an opaque, owner-scoped lookup ID is persisted. No credentials, checkout
// URLs, payment amounts or addresses belong in browser storage.
export function paymentRecoveryKey(
  owner: number,
  purpose: PaymentPurpose,
  modelId: number
): string {
  return `payment-request:${owner}:${purpose}:${modelId}`
}

export function readPaymentRecovery(key: string): string | null {
  const id = localStorage.getItem(key)
  if (id && !/^[0-9a-f-]{36}$/i.test(id)) {
    throw new Error('Invalid payment recovery reference')
  }
  return id
}
