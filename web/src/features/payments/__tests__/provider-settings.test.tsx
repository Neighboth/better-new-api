import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { VerifiedPaymentSettings } from '../components/verified-payment-settings'
import { useVerifiedPaymentSettingsSave } from '../hooks/use-verified-payment-settings-save'
import { gatewayConfig, paymentTestClient } from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function PaymentSettingsEditor() {
  const settings = useVerifiedPaymentSettingsSave()
  return (
    <>
      <button
        type='button'
        onClick={() => void settings.save()}
        disabled={settings.isSaving}
      >
        Save all settings
      </button>
      <VerifiedPaymentSettings registerSave={settings.register} />
    </>
  )
}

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
      <PaymentSettingsEditor />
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
    screen.getByRole('switch', {
      name: 'Clear credentials for this environment',
    })
  )
  await user.click(
    screen.getByRole('switch', { name: 'Use sandbox environment' })
  )
  await user.click(screen.getByRole('button', { name: 'Save all settings' }))
  await screen.findByText('Payment settings saved')
  expect(put).toHaveBeenCalledOnce()
  expect(put.mock.calls[0][1]).toMatchObject({
    sandbox: true,
    production: { api_key: 'local-production-key' },
    test: {
      api_key: 'local-sandbox-key',
      clear_credentials: true,
      test_case: 'success',
    },
  })
  await waitFor(() => expect(screen.getByLabelText('API key')).toHaveValue(''))
  await user.click(screen.getByRole('tab', { name: 'Production credentials' }))
  expect(screen.getByLabelText('API key')).toHaveValue('')
  await user.click(screen.getByRole('button', { name: 'Save all settings' }))
  expect(put).toHaveBeenCalledOnce()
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
      <PaymentSettingsEditor />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const minimum = await screen.findByRole('textbox', {
    name: 'Minimum amount (USD)',
  })
  await user.clear(minimum)
  await user.type(minimum, '10.001')
  await user.click(screen.getByRole('button', { name: 'Save all settings' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Enter an exact USD amount within the provider limits'
  )
  expect(put).not.toHaveBeenCalled()
  client.clear()
})

test('PayGate and CryptoNow have their own headings without sandbox, enable, or local save controls', async () => {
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
      <PaymentSettingsEditor />
    </PaymentTestProvider>
  )
  expect(
    await screen.findByRole('heading', { name: 'CryptoNow' })
  ).toBeInTheDocument()
  expect(
    screen.getByRole('heading', { name: 'PayGate.to' })
  ).toBeInTheDocument()
  expect(
    screen.queryByRole('switch', { name: 'Use sandbox environment' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('tab', { name: 'Sandbox credentials' })
  ).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Enable provider')).not.toBeInTheDocument()
  expect(
    screen.queryAllByText(
      /does not document a sandbox|No sandbox is documented/
    )
  ).toHaveLength(0)
  expect(
    screen.queryByRole('button', { name: 'Save provider settings' })
  ).not.toBeInTheDocument()
  client.clear()
})

test('global save keeps typed secrets when the provider rejects the configuration', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: [structuredClone(gatewayConfig)] },
  })
  vi.spyOn(api, 'put').mockRejectedValue(new Error('offline'))
  render(
    <PaymentTestProvider client={client}>
      <PaymentSettingsEditor />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const key = await screen.findByLabelText('API key')
  await user.type(key, 'retry-production-key')
  await user.click(screen.getByRole('button', { name: 'Save all settings' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Payment settings could not be saved'
  )
  expect(key).toHaveValue('retry-production-key')
  client.clear()
})
