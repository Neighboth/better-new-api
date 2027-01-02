import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import type { ComponentProps } from 'react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { VerifiedPaymentDialog } from '../components/verified-payment-dialog'
import { paymentRecoveryKey } from '../lib/payment-recovery'
import type { ModelDonationInfo, PaymentOrderInput } from '../types'
import {
  cryptoProvider,
  paymentOrder,
  paymentTestClient,
  provider,
} from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

const clients: ReturnType<typeof paymentTestClient>[] = []
const info: ModelDonationInfo = {
  model_id: 42,
  enabled: true,
  providers: [provider],
  minimum_usd: 10,
  amount_options: [10, 25, 50],
}
function setup(
  overrides: Partial<ComponentProps<typeof VerifiedPaymentDialog>> = {}
) {
  const client = paymentTestClient()
  clients.push(client)
  const close = vi.fn()
  const props = {
    open: true,
    onOpenChange: close,
    providers: [provider],
    purpose: 'model_donation' as const,
    modelId: 42,
    donationInfo: info,
    ...overrides,
  }
  const content = (extra: Partial<typeof props> = {}) => (
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog {...props} {...extra} />
    </PaymentTestProvider>
  )
  const view = render(content())
  return { close, user: userEvent.setup(), view, content }
}
async function confirmPayment(
  user: ReturnType<typeof userEvent.setup>,
  name = 'Stripe'
) {
  await user.click(await screen.findByRole('button', { name }))
  const summary = await screen.findByRole('alertdialog')
  await user.click(
    within(summary).getByRole('button', { name: 'Confirm Payment' })
  )
}
beforeEach(() => {
  localStorage.clear()
  useAuthStore.getState().auth.setUser({ id: 7, username: 'donor', role: 1 })
  vi.spyOn(window, 'open').mockReturnValue(null)
})
afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
  localStorage.clear()
})

test('wallet presets lead through a confirmation summary to checkout and close the donation dialog', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: paymentOrder } })
  const { user, close } = setup()
  await user.click(screen.getByRole('button', { name: /\$25/ }))
  expect(screen.getByRole('spinbutton', { name: 'Custom Amount' })).toHaveValue(
    25
  )
  await user.click(screen.getByRole('button', { name: 'Stripe' }))
  expect(post).not.toHaveBeenCalled()
  expect(screen.getByRole('alertdialog')).toHaveTextContent('Donation amount')
  await user.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: 'Confirm Payment',
    })
  )
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  expect(post.mock.calls[0][1]).toMatchObject({
    model_id: 42,
    purpose: 'model_donation',
    amount_usd: '25.00',
  })
  expect(window.open).toHaveBeenCalledWith(
    paymentOrder.checkout_url,
    '_blank',
    'noopener,noreferrer'
  )
  expect(localStorage.length).toBe(0)
  expect(screen.queryByText('Refresh payment status')).not.toBeInTheDocument()
})
test('provider limits disable unavailable choices while fixed products use their own price and cancel creates nothing', async () => {
  const post = vi.spyOn(api, 'post')
  const { user } = setup({
    providers: [
      {
        ...provider,
        id: 'creem:fixed',
        name: 'Fixed product',
        minimum_usd: '15.00',
        maximum_usd: '15.00',
      },
      { ...provider, id: 'epay:offline', name: 'Offline', available: false },
    ],
  })
  expect(screen.getByRole('button', { name: /Offline/ })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Fixed product' }))
  const summary = screen.getByRole('alertdialog')
  expect(summary).toHaveTextContent('Donation amount$15')
  await user.click(within(summary).getByRole('button', { name: 'Cancel' }))
  expect(post).not.toHaveBeenCalled()
})
test('an ambiguous create failure freezes the form and retries the original request identity', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(new AxiosError('lost response'))
    .mockResolvedValueOnce({ data: { success: true, data: paymentOrder } })
  const { user, close } = setup()
  await confirmPayment(user)
  await screen.findByRole('button', { name: 'Check payment' })
  expect(
    screen.getByRole('spinbutton', { name: 'Custom Amount' })
  ).toBeDisabled()
  const original = structuredClone(post.mock.calls[0][1])
  await user.click(screen.getByRole('button', { name: 'Check payment' }))
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  expect(post).toHaveBeenCalledTimes(2)
  expect(post.mock.calls[1][1]).toEqual(original)
})
test('a stored request is recovered read-only and a failed lookup cannot create a replacement order', async () => {
  const requestId = crypto.randomUUID()
  localStorage.setItem(paymentRecoveryKey(7, 'model_donation', 42), requestId)
  const post = vi.spyOn(api, 'post')
  const get = vi
    .spyOn(api, 'get')
    .mockRejectedValue(new AxiosError('unavailable'))
  const { user } = setup()
  expect(
    screen.getByRole('spinbutton', { name: 'Custom Amount' })
  ).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Check payment' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      `/api/payments/requests/${requestId}`,
      expect.anything()
    )
  )
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Check payment' })).toBeEnabled()
  )
  expect(post).not.toHaveBeenCalled()
  expect(
    localStorage.getItem(paymentRecoveryKey(7, 'model_donation', 42))
  ).toBe(requestId)
})
test.each(['account', 'model'] as const)(
  'changing %s scope prevents a pending response from opening the old checkout',
  async (scope) => {
    let resolve!: (value: { data: unknown }) => void
    const response = new Promise<{ data: unknown }>((done) => {
      resolve = done
    })
    vi.spyOn(api, 'post').mockReturnValue(response)
    const { user, view, content, close } = setup()
    await confirmPayment(user)
    if (scope === 'account') {
      act(() =>
        useAuthStore
          .getState()
          .auth.setUser({ id: 8, username: 'other', role: 1 })
      )
    } else view.rerender(content({ modelId: 43 }))
    await act(async () =>
      resolve({ data: { success: true, data: paymentOrder } })
    )
    expect(window.open).not.toHaveBeenCalled()
    expect(close).not.toHaveBeenCalled()
    expect(
      screen.getByRole('spinbutton', { name: 'Custom Amount' })
    ).toBeEnabled()
  }
)
test.each(['getItem', 'setItem'] as const)(
  'unavailable %s recovery storage prevents payment creation',
  async (method) => {
    vi.spyOn(Storage.prototype, method).mockImplementation(() => {
      throw new DOMException('blocked')
    })
    const post = vi.spyOn(api, 'post')
    const { user } = setup()
    if (method === 'setItem') await confirmPayment(user)
    expect(await screen.findByRole('alert')).toBeVisible()
    expect(post).not.toHaveBeenCalled()
  }
)
test('a definite rejection permits correction with a fresh request ID', async () => {
  const rejection = new AxiosError(
    'rejected',
    'ERR_BAD_REQUEST',
    undefined,
    undefined,
    { status: 400 } as never
  )
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(rejection)
    .mockResolvedValueOnce({ data: { success: true, data: paymentOrder } })
  const { user, close } = setup()
  await confirmPayment(user)
  await screen.findByRole('alert')
  const amount = screen.getByRole('spinbutton', { name: 'Custom Amount' })
  expect(amount).toBeEnabled()
  await user.clear(amount)
  await user.type(amount, '15')
  await confirmPayment(user)
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  const first = post.mock.calls[0][1] as PaymentOrderInput
  const second = post.mock.calls[1][1] as PaymentOrderInput
  expect(first.request_id).not.toBe(second.request_id)
  expect(second.amount_usd).toBe('15.00')
})
test('a guest can supply a receipt email and use the same confirmation flow without signing in', async () => {
  useAuthStore.getState().auth.reset()
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: paymentOrder } })
  const { user, close } = setup()
  await user.type(
    screen.getByRole('textbox', { name: 'Email for payment receipt' }),
    'guest@example.test'
  )
  await confirmPayment(user)
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  expect(post.mock.calls[0][1]).toMatchObject({
    email: 'guest@example.test',
    purpose: 'model_donation',
  })
})
test('late model information initializes the same amount presets as the wallet settings', async () => {
  let resolve!: (value: { data: unknown }) => void
  vi.spyOn(api, 'get').mockReturnValue(
    new Promise((done) => {
      resolve = done
    })
  )
  setup({ donationInfo: undefined })
  expect(
    screen.getByRole('spinbutton', { name: 'Custom Amount' })
  ).toBeDisabled()
  await act(async () =>
    resolve({
      data: { success: true, data: { ...info, amount_options: [25, 50] } },
    })
  )
  await waitFor(() =>
    expect(
      screen.getByRole('spinbutton', { name: 'Custom Amount' })
    ).toHaveValue(25)
  )
  expect(screen.getByRole('button', { name: 'Stripe' })).toBeEnabled()
})
test('manual crypto donations show only eligible networks and retry a lost response with the same request ID', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(new AxiosError('lost'))
    .mockResolvedValueOnce({
      data: { success: true, data: { id: 7, reference_code: 'DONATION-7' } },
    })
    .mockResolvedValueOnce({ data: { success: true } })
  const donationInfo = {
    ...info,
    crypto_wallets: [
      {
        id: 'expensive',
        network: 'Network A',
        address: 'NOT-ELIGIBLE',
        min_deposit: 11,
      },
      {
        id: 'eligible',
        network: 'Network B',
        address: 'TEST-ONLY',
        min_deposit: 9,
      },
    ],
  }
  const { user } = setup({
    providers: [{ ...cryptoProvider, minimum_usd: '10.00' }],
    donationInfo,
  })
  await confirmPayment(user, 'Crypto')
  expect(await screen.findByText('TEST-ONLY')).toBeVisible()
  expect(screen.queryByText('NOT-ELIGIBLE')).not.toBeInTheDocument()
  await user.type(
    screen.getByRole('textbox', { name: /Transaction Hash/ }),
    'fixture-txid'
  )
  await user.click(screen.getByRole('button', { name: 'Submit Payment' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Submit Payment' })).toBeEnabled()
  )
  await user.click(screen.getByRole('button', { name: 'Submit Payment' }))
  expect(await screen.findByText('DONATION-7')).toBeVisible()
  expect(post.mock.calls[0][1]).toEqual(post.mock.calls[1][1])
  expect(post.mock.calls[1][1]).toMatchObject({
    wallet_id: 'eligible',
    purpose: 'model_donation',
    model_id: 42,
    amount_usd: '10.00',
  })
  expect(
    screen.queryByText(/will be credited to your account/)
  ).not.toBeInTheDocument()
})
