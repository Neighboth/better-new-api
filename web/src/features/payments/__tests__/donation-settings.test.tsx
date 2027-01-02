import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { ModelDonationBanner } from '../components/model-donation-banner'
import { ModelDonationSettings } from '../components/model-donation-settings'
import type { ModelDonationValue } from '../types'
import { paymentTestClient, provider } from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
})

function DonationEditor() {
  const [value, setValue] = useState<ModelDonationValue>({
    enabled: true,
    providers: ['stripe'],
  })
  return <ModelDonationSettings value={value} onChange={setValue} />
}

test('donation multiselect keeps separate EPay and direct link instances selectable together and permits removing inactive history', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: [
        { ...provider, id: 'epay:first', name: 'First EPay' },
        { ...provider, id: 'epay:second', name: 'Second EPay' },
        { ...provider, id: 'direct:first', name: 'First link' },
        { ...provider, id: 'direct:second', name: 'Second link' },
      ],
    },
  })
  render(
    <PaymentTestProvider client={client}>
      <DonationEditor />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const methods = await screen.findByRole('combobox', {
    name: 'Donation payment methods',
  })
  expect(
    screen.getByText(/Stripe.*Inactive historical selection/)
  ).toBeInTheDocument()
  await user.click(methods)
  for (const name of [
    'First EPay',
    'Second EPay',
    'First link',
    'Second link',
  ]) {
    const option = await screen.findByRole('option', { name })
    await user.click(option)
    expect(option).toHaveAttribute('aria-selected', 'true')
  }
  const historical = screen.getByRole('option', {
    name: /Stripe.*Inactive historical selection/,
  })
  expect(historical).toHaveAttribute('aria-selected', 'true')
  await user.click(historical)
  expect(
    screen.queryByRole('option', { name: /Stripe/ })
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('switch', { name: 'Request donations' }))
  expect(
    screen.queryByRole('combobox', { name: 'Donation payment methods' })
  ).not.toBeInTheDocument()
  client.clear()
})

test('provider loading failure shows retry rather than presenting historical selections as active', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockRejectedValue(new Error('offline'))
  render(
    <PaymentTestProvider client={client}>
      <DonationEditor />
    </PaymentTestProvider>
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Payment providers could not be loaded'
  )
  expect(
    screen.getByText(/Stripe.*Inactive historical selection/)
  ).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
  client.clear()
})

test('an anonymous donation opens the wallet amount and provider selector without requiring login', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { model_id: 42, enabled: true, providers: [provider] },
    },
  })
  const post = vi.spyOn(api, 'post')
  const login = vi.fn()
  render(
    <PaymentTestProvider client={client}>
      <ModelDonationBanner modelId={42} onRequireLogin={login} />
    </PaymentTestProvider>
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Donate' }))
  expect(screen.getByText('Help us keep this model active')).toBeInTheDocument()
  expect(login).not.toHaveBeenCalled()
  expect(
    screen.getByRole('spinbutton', { name: 'Custom Amount' })
  ).toBeVisible()
  expect(post).not.toHaveBeenCalled()
  client.clear()
})

test('a donation banner with no available provider disables payment but keeps the explanation', async () => {
  const client = paymentTestClient()
  useAuthStore.getState().auth.setUser({ id: 7, username: 'donor', role: 1 })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        model_id: 42,
        enabled: true,
        providers: [{ ...provider, available: false }],
      },
    },
  })
  render(
    <PaymentTestProvider client={client}>
      <ModelDonationBanner modelId={42} />
    </PaymentTestProvider>
  )
  expect(await screen.findByRole('button', { name: 'Donate' })).toBeDisabled()
  expect(
    screen.getByText('No active payment provider is available')
  ).toBeInTheDocument()
  client.clear()
})
