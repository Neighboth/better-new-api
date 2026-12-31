import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { VerifiedPaymentDialog } from '../components/verified-payment-dialog'
import { paymentRecoveryKey } from '../lib/payment-recovery'
import {
  cryptoProvider,
  paymentOrder,
  paymentTestClient,
  provider,
} from './fixtures'
import { PaymentTestProvider } from './payment-test-provider'

beforeEach(() => {
  localStorage.clear()
  useAuthStore.getState().auth.setUser({ id: 7, username: 'donor', role: 1 })
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
})

test('direct donation link opens the configured checkout without creating a payment order', async () => {
  const client = paymentTestClient()
  const post = vi.spyOn(api, 'post')
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[
          {
            ...provider,
            id: 'direct_link',
            name: 'Direct support',
            checkout_url: 'https://merchant.example/support',
          },
        ]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  await userEvent.click(screen.getByRole('button', { name: 'Direct support' }))
  expect(open).toHaveBeenCalledWith(
    'https://merchant.example/support',
    '_blank',
    'noopener,noreferrer'
  )
  expect(post).not.toHaveBeenCalled()
  expect(localStorage.length).toBe(0)
  client.clear()
})

test('selecting providers applies exact minimums and cancel never creates an order', async () => {
  const client = paymentTestClient()
  const post = vi.spyOn(api, 'post')
  const close = vi.fn()
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={close}
        providers={[
          provider,
          cryptoProvider,
          { ...provider, id: 'paygate', name: 'PayGate.to', available: false },
        ]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  expect(screen.getByRole('button', { name: /PayGate.to/ })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'NOWPayments' }))
  const amount = screen.getByRole('textbox', { name: 'Amount (USD)' })
  expect(amount).toHaveValue('20.00')
  await user.clear(amount)
  await user.type(amount, '19.999')
  expect(
    screen.getByRole('button', { name: 'Continue to payment' })
  ).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(close).toHaveBeenCalledWith(false)
  expect(post).not.toHaveBeenCalled()
  client.clear()
})

test('fixed-price donations lock the product amount and switching to an external link explains manual review', async () => {
  const client = paymentTestClient()
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[
          {
            ...provider,
            id: 'creem:fixed',
            name: 'Creem · Example',
            minimum_usd: '15.00',
            maximum_usd: '15.00',
          },
          { ...provider, id: 'direct_link', name: 'External merchant' },
        ]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const amount = screen.getByRole('textbox', { name: 'Amount (USD)' })
  expect(amount).toHaveValue('15.00')
  expect(amount).toHaveAttribute('readonly')
  await userEvent
    .setup()
    .click(screen.getByRole('button', { name: 'External merchant' }))
  expect(amount).not.toHaveAttribute('readonly')
  expect(screen.getByText(/Keep your receipt/)).toBeVisible()
  expect(screen.queryByText(/Only a verified provider callback/)).toBeNull()
  client.clear()
})

test.each(['shopier', 'direct:custom'])(
  'recovering a %s donation explains manual verification even with a different first provider',
  async (id) => {
    const client = paymentTestClient()
    localStorage.setItem(
      paymentRecoveryKey(7, 'model_donation', 42),
      crypto.randomUUID()
    )
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { ...paymentOrder, provider: id, review_required: true },
      },
    })
    render(
      <PaymentTestProvider client={client}>
        <VerifiedPaymentDialog
          open
          onOpenChange={vi.fn()}
          providers={[provider]}
          purpose='model_donation'
          modelId={42}
        />
      </PaymentTestProvider>
    )
    expect(await screen.findByText(paymentOrder.id)).toBeVisible()
    expect(screen.getByText(/Keep your receipt/)).toBeVisible()
    expect(screen.queryByText(/Only a verified provider callback/)).toBeNull()
    client.clear()
  }
)

test('manual donations show eligible wallets, submit once for review and keep donation history separate', async () => {
  const client = paymentTestClient()
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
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
        },
      },
    })
    .mockResolvedValue({ data: { success: true, data: { items: [] } } })
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: { success: true, data: { id: 7, reference_code: 'CR-FAKE' } },
    })
    .mockResolvedValueOnce({ data: { success: true } })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[{ ...provider, id: 'crypto', name: 'Crypto' }]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const proceed = screen.getByRole('button', { name: 'Continue to payment' })
  await waitFor(() => expect(proceed).toBeEnabled())
  await user.click(proceed)
  expect(await screen.findByText('TEST-ONLY')).toBeVisible()
  expect(screen.queryByText('NOT-ELIGIBLE')).not.toBeInTheDocument()
  await user.type(
    screen.getByRole('textbox', { name: /Transaction Hash/ }),
    'fixture-txid'
  )
  await user.click(screen.getByRole('button', { name: 'Submit Payment' }))
  expect(await screen.findByText('CR-FAKE')).toBeVisible()
  expect(
    screen.queryByText(/will be credited to your account/)
  ).not.toBeInTheDocument()
  expect(post.mock.calls[0][1]).toMatchObject({
    wallet_id: 'eligible',
    amount_usd: '10.00',
    purpose: 'model_donation',
    model_id: 42,
    request_id: expect.any(String),
  })
  expect(post.mock.calls[1][1]).toMatchObject({
    id: 7,
    tx_hash: 'fixture-txid',
  })
  post
    .mockResolvedValueOnce({
      data: { success: true, data: { id: 8, reference_code: 'SECOND' } },
    })
    .mockResolvedValueOnce({ data: { success: true } })
  await user.click(screen.getByRole('button', { name: 'Submit New Notice' }))
  await user.type(
    screen.getByRole('textbox', { name: /Transaction Hash/ }),
    'second-txid'
  )
  await user.click(screen.getByRole('button', { name: 'Submit Payment' }))
  expect(await screen.findByText('SECOND')).toBeVisible()
  expect(post.mock.calls[2][1]).not.toEqual(post.mock.calls[0][1])
  await user.click(screen.getByRole('tab', { name: 'My Payment History' }))
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith(
      expect.stringContaining('purpose=model_donation')
    )
  )
  client.clear()
})

test('manual donation waits for wallets and refuses amounts below all network minima', async () => {
  const client = paymentTestClient()
  let resolveWallets!: (value: { data: unknown }) => void
  const walletsResponse = new Promise<{ data: unknown }>((resolve) => {
    resolveWallets = resolve
  })
  vi.spyOn(api, 'get').mockReturnValue(walletsResponse)
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[{ ...provider, id: 'crypto', name: 'Crypto' }]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const proceed = screen.getByRole('button', { name: 'Continue to payment' })
  expect(proceed).toBeDisabled()
  resolveWallets({
    data: {
      success: true,
      data: {
        crypto_wallets: [
          { id: 'a', network: 'Network A', address: 'TEST', min_deposit: 12 },
        ],
      },
    },
  })
  expect(await screen.findByRole('alert')).toHaveTextContent('12.00')
  expect(proceed).toBeDisabled()
  const user = userEvent.setup()
  const amount = screen.getByRole('textbox', { name: 'Amount (USD)' })
  await user.clear(amount)
  await user.type(amount, '12.00')
  expect(proceed).toBeEnabled()
  expect(
    screen.queryByText(/Only a verified provider callback/)
  ).not.toBeInTheDocument()
  client.clear()
})

test('manual donation retries a lost response with the original request identity', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        crypto_wallets: [{ id: 'a', network: 'Network A', address: 'TEST' }],
      },
    },
  })
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(new AxiosError('lost'))
    .mockResolvedValueOnce({
      data: { success: true, data: { id: 7, reference_code: 'RETRY' } },
    })
    .mockResolvedValueOnce({ data: { success: true } })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[{ ...provider, id: 'crypto', name: 'Crypto' }]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  const proceed = screen.getByRole('button', { name: 'Continue to payment' })
  await waitFor(() => expect(proceed).toBeEnabled())
  await user.click(proceed)
  await user.type(
    await screen.findByRole('textbox', { name: /Transaction Hash/ }),
    'fixture-txid'
  )
  await user.click(screen.getByRole('button', { name: 'Submit Payment' }))
  await user.click(
    await screen.findByRole('button', { name: 'Submit Payment' })
  )
  expect(await screen.findByText('RETRY')).toBeVisible()
  expect(post.mock.calls[0][1]).toMatchObject({
    request_id: expect.any(String),
  })
  expect(post.mock.calls[0][1]).toEqual(post.mock.calls[1][1])
  client.clear()
})

test('an ambiguous failure freezes inputs and explicit retry sends exactly the same payment request', async () => {
  const client = paymentTestClient()
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(new AxiosError('lost response'))
    .mockResolvedValueOnce({ data: { success: true, data: paymentOrder } })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Continue to payment' }))
  await screen.findByRole('button', { name: 'Retry same payment request' })
  expect(screen.getByRole('textbox', { name: 'Amount (USD)' })).toBeDisabled()
  const original = structuredClone(post.mock.calls[0][1])
  await user.click(
    screen.getByRole('button', { name: 'Retry same payment request' })
  )
  expect(
    await screen.findByRole('link', { name: 'Go to Payment Page' })
  ).toHaveAttribute('href', paymentOrder.checkout_url)
  expect(post).toHaveBeenCalledTimes(2)
  expect(post.mock.calls[1][1]).toEqual(original)
  expect(original).toMatchObject({
    purpose: 'model_donation',
    model_id: 42,
    amount_usd: '10.00',
  })
  client.clear()
})

test('an ambiguous payment recovers by owner-scoped GET after remount without another POST', async () => {
  const client = paymentTestClient()
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValue(new AxiosError('lost response'))
  const content = (
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const view = render(content)
  await userEvent.click(
    screen.getByRole('button', { name: 'Continue to payment' })
  )
  await screen.findByRole('button', { name: 'Retry same payment request' })
  const original = post.mock.calls[0][1] as { request_id: string }
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: paymentOrder } })
  view.unmount()
  render(content)
  await screen.findByRole('link', { name: 'Go to Payment Page' })
  expect(get).toHaveBeenCalledWith(
    `/api/payments/requests/${original.request_id}`,
    expect.anything()
  )
  expect(post).toHaveBeenCalledOnce()
  client.clear()
})

test('switching account never displays the previous account payment instructions', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Continue to payment' })
  )
  await screen.findByRole('link', { name: 'Go to Payment Page' })
  act(() =>
    useAuthStore.getState().auth.setUser({ id: 8, username: 'other', role: 1 })
  )
  expect(
    screen.queryByRole('link', { name: 'Go to Payment Page' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Continue to payment' })
  ).toBeEnabled()
  client.clear()
})

test('secure crypto orders use callback status and never expose manual TxID submission', async () => {
  const client = paymentTestClient()
  const order = {
    ...paymentOrder,
    provider: 'nowpayments',
    checkout_url: undefined,
    pay_address: 'fixture-crypto-address',
    pay_amount: '20.1',
    pay_currency: 'usdttrc20',
    network: 'trx',
    amount_usd: '20.00',
  } as const
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: order } })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: order } })
  const success = vi.fn()
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[cryptoProvider]}
        purpose='model_donation'
        modelId={42}
        onSuccess={success}
      />
    </PaymentTestProvider>
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Continue to payment' })
  )
  await screen.findByText(order.pay_address)
  expect(
    screen.queryByRole('textbox', { name: /TxID/ })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Submit Payment' })
  ).not.toBeInTheDocument()
  expect(success).not.toHaveBeenCalled()
  get.mockResolvedValue({
    data: { success: true, data: { ...order, status: 'paid' } },
  })
  await userEvent.click(
    screen.getByRole('button', { name: 'Refresh payment status' })
  )
  await screen.findByText('Payment confirmed')
  expect(success).toHaveBeenCalledOnce()
  expect(post).toHaveBeenCalledOnce()
  expect(
    get.mock.calls.every(([path]) =>
      String(path).startsWith('/api/payments/orders/')
    )
  ).toBe(true)
  client.clear()
})

test('a confirmed payment permits a separate new payment only after explicit user action', async () => {
  const client = paymentTestClient()
  const paid = { ...paymentOrder, status: 'paid' }
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: paid } })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: paid },
  })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Continue to payment' })
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Start another payment' })
  )
  expect(
    screen.getByRole('button', { name: 'Continue to payment' })
  ).toBeEnabled()
  expect(post).toHaveBeenCalledOnce()
  client.clear()
})

test('a definite provider rejection allows correction without reusing the rejected request', async () => {
  const client = paymentTestClient()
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
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Continue to payment' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Payment request could not be completed'
  )
  expect(screen.getByRole('textbox', { name: 'Amount (USD)' })).toBeEnabled()
  await user.clear(screen.getByRole('textbox', { name: 'Amount (USD)' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Amount (USD)' }),
    '15.00'
  )
  await user.click(screen.getByRole('button', { name: 'Continue to payment' }))
  await screen.findByRole('link', { name: 'Go to Payment Page' })
  const first = post.mock.calls[0][1] as { request_id: string }
  const next = post.mock.calls[1][1] as {
    request_id: string
    amount_usd: string
  }
  expect(next.request_id).not.toBe(first.request_id)
  expect(next.amount_usd).toBe('15.00')
  client.clear()
})

test('failed read-only recovery blocks creation instead of minting a replacement payment', async () => {
  const client = paymentTestClient()
  localStorage.setItem(
    paymentRecoveryKey(7, 'model_donation', 42),
    paymentOrder.id
  )
  const post = vi.spyOn(api, 'post')
  const get = vi
    .spyOn(api, 'get')
    .mockRejectedValue(new AxiosError('lookup unavailable'))
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Recovering a previous payment request'
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Refresh payment status' })
    ).toBeEnabled()
  )
  expect(get).toHaveBeenCalledWith(
    `/api/payments/requests/${paymentOrder.id}`,
    expect.anything()
  )
  expect(
    screen.queryByRole('button', { name: 'Continue to payment' })
  ).not.toBeInTheDocument()
  expect(post).not.toHaveBeenCalled()
  client.clear()
})

test('unavailable recovery storage prevents any payment POST', async () => {
  const client = paymentTestClient()
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new DOMException('blocked')
  })
  const post = vi.spyOn(api, 'post')
  render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Do not start another payment'
  )
  expect(
    screen.queryByRole('button', { name: 'Continue to payment' })
  ).not.toBeInTheDocument()
  expect(post).not.toHaveBeenCalled()
  client.clear()
})

test('changing model scope never reuses another model payment instructions', async () => {
  const client = paymentTestClient()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: paymentOrder },
  })
  const view = render(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={42}
      />
    </PaymentTestProvider>
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Continue to payment' })
  )
  await screen.findByRole('link', { name: 'Go to Payment Page' })
  view.rerender(
    <PaymentTestProvider client={client}>
      <VerifiedPaymentDialog
        open
        onOpenChange={vi.fn()}
        providers={[provider]}
        purpose='model_donation'
        modelId={43}
      />
    </PaymentTestProvider>
  )
  expect(
    screen.queryByRole('link', { name: 'Go to Payment Page' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByRole('button', { name: 'Continue to payment' })
  ).toBeEnabled()
  client.clear()
})
