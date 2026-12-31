import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { VerifiedPaymentSettings } from '../components/verified-payment-settings'
import { gatewayConfig, paymentTestClient } from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test('production and sandbox secrets stay separate and typed secrets clear after successful save', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [structuredClone(gatewayConfig)] },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentSettings />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const production = await screen.findByLabelText('API key')
  expect(production).toHaveValue('')
  expect(production).toHaveAttribute('type', 'password')
  await user.type(production, 'local-production-key')
  await user.click(screen.getByRole('tab', { name: 'Sandbox credentials' }))
  const sandbox = screen.getByLabelText('API key')
  expect(sandbox).toHaveValue('')
  await user.type(sandbox, 'local-sandbox-key')
  await user.click(
    screen.getByRole('checkbox', {
      name: 'Clear credentials for this environment',
    })
  )
  await user.click(
    screen.getByRole('checkbox', { name: 'Use sandbox environment' })
  )
  await user.click(
    screen.getByRole('button', { name: 'Save provider settings' })
  )
  await screen.findByText('Payment settings saved')
  expect(put).toHaveBeenCalledOnce()
  expect(put.mock.calls[0][1]).toMatchObject({
    sandbox: true,
    production: { api_key: 'local-production-key', clear_credentials: false },
    test: {
      api_key: 'local-sandbox-key',
      clear_credentials: true,
      test_case: 'success',
    },
  })
  await waitFor(() => expect(screen.getByLabelText('API key')).toHaveValue(''))
  await user.click(screen.getByRole('tab', { name: 'Production credentials' }))
  expect(screen.getByLabelText('API key')).toHaveValue('')
  client.clear()
})

test('fractional-cent provider limits are rejected before configuration is sent', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [structuredClone(gatewayConfig)] },
  })
  const put = vi.spyOn(api, 'put')
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentSettings />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const minimum = await screen.findByRole('textbox', {
    name: 'Minimum amount (USD)',
  })
  await user.clear(minimum)
  await user.type(minimum, '10.001')
  await user.click(
    screen.getByRole('button', { name: 'Save provider settings' })
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Enter an exact USD amount within the provider limits'
  )
  expect(put).not.toHaveBeenCalled()
  client.clear()
})

test('PayGate exposes no undocumented sandbox controls and CryptoNow cannot be enabled', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: [
        { ...gatewayConfig, provider: 'paygate' },
        { ...gatewayConfig, provider: 'cryptonow' },
      ],
    },
  })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentSettings />
    </PaymentTestProvider>
  )
  expect(await screen.findByText(/CryptoNow is disabled:/)).toBeInTheDocument()
  expect(
    screen.queryByRole('checkbox', { name: 'Use sandbox environment' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('tab', { name: 'Sandbox credentials' })
  ).not.toBeInTheDocument()
  expect(
    screen.getAllByRole('checkbox', { name: 'Enable provider' })
  ).toHaveLength(1)
  client.clear()
})
