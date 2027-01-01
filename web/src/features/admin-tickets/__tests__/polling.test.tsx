import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { AdminTicketsPage } from '..'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))
vi.mock('sonner', () => ({ toast: { error: vi.fn() } }))

const ticket = {
  id: 27,
  user_id: 3,
  title: 'Payment',
  status: 'open',
  category: 'billing',
  priority: 'normal',
  last_reply_at: 100,
}
const response = (title = 'Payment') => ({
  data: { success: true, data: { items: [{ ...ticket, title }], total: 25 } },
})

beforeEach(() => {
  vi.useFakeTimers()
  vi.mocked(api.get).mockResolvedValue(response())
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
})

test('three second polls refresh tickets silently and preserve selection, page and an unsubmitted search', async () => {
  await act(async () => render(<AdminTicketsPage />))
  fireEvent.click(screen.getByRole('button', { name: 'Next' }))
  await act(async () => {})
  fireEvent.click(screen.getByRole('checkbox', { name: '#27' }))
  fireEvent.change(
    screen.getByPlaceholderText('Search by user or subject...'),
    { target: { value: 'draft search' } }
  )
  vi.mocked(api.get).mockResolvedValue(response('New reply'))

  await act(async () => vi.advanceTimersByTimeAsync(3000))

  expect(screen.getByText('New reply')).toBeVisible()
  expect(screen.getByRole('checkbox', { name: '#27' })).toBeChecked()
  expect(
    screen.getByPlaceholderText('Search by user or subject...')
  ).toHaveValue('draft search')
  expect(api.get).toHaveBeenLastCalledWith(
    '/api/admin/ticket',
    expect.objectContaining({
      signal: expect.any(AbortSignal),
      skipErrorHandler: true,
      skipBusinessError: true,
      params: expect.objectContaining({ page: 2, search: undefined }),
    })
  )
})

test('an unfinished poll blocks overlapping polls and failures retain the existing table without a toast', async () => {
  await act(async () => render(<AdminTicketsPage />))
  const pending = deferredTicketResponse()
  vi.mocked(api.get).mockReturnValueOnce(pending.promise)
  await act(async () => vi.advanceTimersByTimeAsync(3000))
  await act(async () => vi.advanceTimersByTimeAsync(6000))
  expect(api.get).toHaveBeenCalledTimes(2)
  expect(screen.getByText('Payment')).toBeVisible()

  await act(async () => pending.reject(new Error('offline')))
  expect(screen.getByText('Payment')).toBeVisible()
  expect(toast.error).not.toHaveBeenCalled()
  await act(async () => vi.advanceTimersByTimeAsync(3000))
  expect(api.get).toHaveBeenCalledTimes(3)
})

test('submitting a search cancels the old poll and ignores its late response', async () => {
  const view = await act(async () => render(<AdminTicketsPage />))
  const pending = deferredTicketResponse()
  vi.mocked(api.get).mockReturnValueOnce(pending.promise)
  await act(async () => vi.advanceTimersByTimeAsync(3000))
  const oldSignal = vi.mocked(api.get).mock.calls.at(-1)?.[1]?.signal
  fireEvent.change(
    screen.getByPlaceholderText('Search by user or subject...'),
    { target: { value: ' new subject ' } }
  )
  vi.mocked(api.get).mockResolvedValue(response('Search result'))
  await act(async () =>
    fireEvent.click(screen.getByRole('button', { name: 'Search' }))
  )
  expect(oldSignal?.aborted).toBe(true)
  await act(async () => pending.resolve(response('Stale result')))
  expect(screen.getByText('Search result')).toBeVisible()
  expect(screen.queryByText('Stale result')).not.toBeInTheDocument()
  await act(async () => vi.advanceTimersByTimeAsync(3000))
  expect(api.get).toHaveBeenLastCalledWith(
    '/api/admin/ticket',
    expect.objectContaining({
      params: expect.objectContaining({ search: 'new subject', page: 1 }),
    })
  )

  const calls = vi.mocked(api.get).mock.calls.length
  view.unmount()
  await act(async () => vi.advanceTimersByTimeAsync(6000))
  expect(api.get).toHaveBeenCalledTimes(calls)
})

function deferredTicketResponse() {
  let resolve!: (value: ReturnType<typeof response>) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<ReturnType<typeof response>>(
    (onResolve, onReject) => {
      resolve = onResolve
      reject = onReject
    }
  )
  return { promise, resolve, reject }
}
