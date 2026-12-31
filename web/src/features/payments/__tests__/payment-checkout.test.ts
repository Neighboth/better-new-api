import { afterEach, expect, test, vi } from 'vitest'

import { submitLegacyCheckout } from '../lib/payment-checkout'
import { safePaymentCheckout } from '../lib/payment-validation'
import { paymentOrder } from './fixtures'

afterEach(() => vi.restoreAllMocks())

test('only Pancake checkout accepts the SDK token fragment', () => {
  const url = 'https://example.invalid/pay#token=session'
  expect(safePaymentCheckout(url, 'waffo_pancake')).toBe(url)
  expect(safePaymentCheckout(url, 'waffo')).toBeUndefined()
  expect(safePaymentCheckout(`${url}#other`, 'waffo_pancake')).toBeUndefined()
  expect(
    safePaymentCheckout('https://example.invalid/pay#token=', 'waffo_pancake')
  ).toBeUndefined()
})

test('Shopier checkout sends the signed form only to the hosted Shopier payment page', () => {
  const submit = vi
    .spyOn(HTMLFormElement.prototype, 'submit')
    .mockImplementation(() => {})
  const order = {
    ...paymentOrder,
    provider: 'shopier' as const,
    checkout_params: { signature: 'fixture' },
    checkout_url: 'https://example.invalid/',
  }
  expect(submitLegacyCheckout(order)).toBe(false)
  expect(
    submitLegacyCheckout({
      ...order,
      checkout_url: 'https://www.shopier.com/ShowProduct/api_pay4.php',
    })
  ).toBe(true)
  expect(submit).toHaveBeenCalledOnce()
})

test('only a pending EPay order posts signed parameters to HTTPS checkout', () => {
  const submit = vi
    .spyOn(HTMLFormElement.prototype, 'submit')
    .mockImplementation(() => {})
  const order = {
    ...paymentOrder,
    provider: 'epay:alipay' as const,
    checkout_url: 'https://gateway.invalid/pay',
    checkout_params: { money: '15.00', sign: 'fixture' },
  }
  expect(submitLegacyCheckout({ ...order, status: 'paid' })).toBe(false)
  expect(
    submitLegacyCheckout({
      ...order,
      checkout_url: 'http://gateway.invalid/pay',
    })
  ).toBe(false)
  expect(submitLegacyCheckout({ ...order, provider: 'stripe' })).toBe(false)
  expect(submitLegacyCheckout(order)).toBe(true)
  expect(submit).toHaveBeenCalledOnce()
  const form = submit.mock.contexts[0] as HTMLFormElement
  expect(form.action).toBe(order.checkout_url)
  expect(form.method).toBe('post')
  expect(new FormData(form).get('sign')).toBe('fixture')
})
