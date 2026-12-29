import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ProxyPool } from '..'

vi.mock('@/lib/api', () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/layout', () => {
  const Box = (props: { children: ReactNode }) => <div>{props.children}</div>
  return { SectionPageLayout: Object.assign(Box, { Title: Box, Content: Box }) }
})

const client = new QueryClient({
  defaultOptions: { queries: { retry: false } },
})
afterEach(() => {
  cleanup()
  client.clear()
  vi.resetAllMocks()
})

function renderPool() {
  const proxies = [1, 2, 3].map((id) => ({
    id,
    name: `Proxy ${id}`,
    url: `https://p${id}.invalid`,
    enabled: true,
    last_tested_at: 0,
    last_test_status: '',
    last_test_error: '',
  }))
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: { success: true, data: url === '/api/proxy-pool/' ? proxies : [] },
  }))
  vi.mocked(api.post).mockResolvedValue({
    data: {
      success: true,
      data: {
        ok: false,
        skipped: true,
        error: 'proxy test capacity is busy',
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <ProxyPool />
    </QueryClientProvider>
  )
  return userEvent.setup()
}

it('stops the batch on a skipped check, surfaces the backend reason and preserves the selected rows', async () => {
  const user = renderPool()
  await user.click(await screen.findByRole('checkbox', { name: 'Select all' }))
  await user.click(screen.getByRole('button', { name: 'Batch Test' }))
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith('proxy test capacity is busy')
  )
  expect(api.post).toHaveBeenCalledTimes(1)
  expect(api.delete).not.toHaveBeenCalled()
  expect(
    screen.queryByRole('button', { name: 'Test & Delete broken' })
  ).not.toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: 'Select all' })).toBeChecked()
})

it('surfaces the backend failure reason instead of a generic test failure', async () => {
  const user = renderPool()
  vi.mocked(api.post).mockResolvedValue({
    data: {
      success: true,
      data: {
        id: 1,
        ok: false,
        error: 'dial tcp 203.0.113.9:443: i/o timeout',
      },
    },
  })
  await user.click(
    (await screen.findAllByRole('button', { name: 'Test proxy' }))[0]
  )
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith(
      'dial tcp 203.0.113.9:443: i/o timeout'
    )
  )
})

it('shows rate-limited test results as a rate limit instead of a generic failure', async () => {
  const user = renderPool()
  vi.mocked(api.post).mockResolvedValue({
    data: {
      success: true,
      data: {
        id: 1,
        ok: false,
        status: 'rate_limited',
        rate_limited: true,
        error: 'Proxy returned HTTP 429 (retry after 90001s)',
      },
    },
  })
  await user.click(
    (await screen.findAllByRole('button', { name: 'Test proxy' }))[0]
  )
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith(
      'Proxy returned HTTP 429 (retry after 90001s)'
    )
  )
  expect(toast.error).not.toHaveBeenCalledWith('Proxy could not be tested')
  expect(api.delete).not.toHaveBeenCalled()
})

it('shows manual proxy test latency and egress IP on success', async () => {
  const user = renderPool()
  vi.mocked(api.post).mockResolvedValue({
    data: {
      success: true,
      data: {
        id: 1,
        ok: true,
        status: 'ok',
        egress_ip: '192.0.2.7',
        latency_ms: 42,
      },
    },
  })
  await user.click(
    (await screen.findAllByRole('button', { name: 'Test proxy' }))[0]
  )
  await waitFor(() =>
    expect(toast.success).toHaveBeenCalledWith(
      expect.stringContaining('192.0.2.7')
    )
  )
  expect(toast.success).toHaveBeenCalledWith(expect.stringContaining('42'))
})

it('shows no inferred type when an inventory proxy has no protocol metadata', async () => {
  renderPool()
  const row = await screen.findByRole('row', { name: /Proxy 1/ })
  const cells = within(row).getAllByRole('cell')
  expect((cells[3].textContent ?? '').trim()).toBe('')
  expect(within(cells[3]).queryByText(/[a-z0-9]/i)).toBeNull()
})
