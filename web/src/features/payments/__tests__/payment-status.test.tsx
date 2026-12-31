import { render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { PaymentOrderStatus } from '../components/payment-order-status'
import { paymentOrder, paymentTestClient } from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

afterEach(() => vi.restoreAllMocks())

test.each(['USD', ''])(
  'a recovered EPay order with currency %j shows the signed local amount without guessing its currency',
  (currency) => {
    const client = paymentTestClient()
    render(
      <PaymentTestProvider client={client}>
        <PaymentOrderStatus
          active={false}
          order={{
            ...paymentOrder,
            provider: 'epay:card',
            pay_amount: '35.00',
            pay_currency: currency,
            checkout_url: 'https://payment.invalid/',
            checkout_params: { money: '35.00' },
          }}
        />
      </PaymentTestProvider>
    )
    expect(screen.getByText('10.00 USD')).toBeVisible()
    expect(screen.getByText('Payment amount (merchant currency)')).toBeVisible()
    expect(screen.getByText('35.00')).toBeVisible()
    client.clear()
  }
)

test('a cancelled order hides all payment instructions', () => {
  const client = paymentTestClient()
  render(
    <PaymentTestProvider client={client}>
      <PaymentOrderStatus
        active={false}
        order={{ ...paymentOrder, status: 'cancelled' }}
      />
    </PaymentTestProvider>
  )
  expect(screen.getByText('Payment failed or expired')).toBeInTheDocument()
  expect(
    screen.queryByRole('link', { name: 'Go to Payment Page' })
  ).not.toBeInTheDocument()
  client.clear()
})

test('sandbox callback success is visibly simulated and never triggers a real balance refresh', async () => {
  const client = paymentTestClient()
  const success = vi.fn()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { ...paymentOrder, environment: 'sandbox', status: 'paid' },
    },
  })
  render(
    <PaymentTestProvider client={client}>
      <PaymentOrderStatus
        active
        order={{ ...paymentOrder, environment: 'sandbox', status: 'paid' }}
        onSuccess={success}
      />
    </PaymentTestProvider>
  )
  expect(
    await screen.findByText(
      'Sandbox payment: no real balance or donation will be credited.'
    )
  ).toBeInTheDocument()
  expect(success).not.toHaveBeenCalled()
  client.clear()
})
