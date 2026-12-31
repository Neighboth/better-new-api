import type { PaymentOrder } from '../types'
import { safePaymentCheckout } from './payment-validation'

// Legacy EPay gateways return signed form parameters. Browser redirects alone
// are never payment proof; this only performs the provider's required POST.
export function submitLegacyCheckout(order: PaymentOrder): boolean {
  const checkout = safePaymentCheckout(order.checkout_url, order.provider)
  if (
    !checkout ||
    !order.checkout_params ||
    order.status !== 'pending' ||
    !(order.provider.startsWith('epay:') || order.provider === 'shopier')
  ) {
    return false
  }
  const form = document.createElement('form')
  form.action = checkout
  form.method = 'POST'
  form.target = '_blank'
  form.rel = 'noopener noreferrer'
  for (const [name, value] of Object.entries(order.checkout_params)) {
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = name
    input.value = value
    form.appendChild(input)
  }
  document.body.appendChild(form)
  try {
    HTMLFormElement.prototype.submit.call(form)
  } finally {
    form.remove()
  }
  return true
}
