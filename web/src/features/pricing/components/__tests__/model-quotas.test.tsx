import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { ModelQuotas } from '../model-quotas'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))
afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.setUser(null)
  vi.resetAllMocks()
})

test('displays only active dimensions of every matching window for the signed-in account', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'demo', role: 1, group: 'free' })
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: [
        { seconds: 60, requests: 3, input: 0, output: 0, total: 0 },
        { seconds: 3600, total: 5000, input: 0, output: 500, requests: 0 },
      ],
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ModelQuotas name='a/b' />
    </QueryClientProvider>
  )
  expect(await screen.findByText('60 seconds')).toBeVisible()
  expect(screen.getByText('3600 seconds')).toBeVisible()
  expect(screen.getByText('Output tokens: 500')).toBeVisible()
  expect(screen.getByText('Total tokens: 5000')).toBeVisible()
  expect(screen.getByText('Requests: 3')).toBeVisible()
  expect(screen.queryByText(/Input tokens/)).not.toBeInTheDocument()
  expect(api.get).toHaveBeenCalledWith('/api/user/rate_limit', {
    params: { model: 'a/b', group: 'free' },
  })
})

test('switching the selected group loads its own model quota instead of reusing another group', async () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'demo', role: 1, group: 'free' })
  vi.mocked(api.get).mockImplementation(async (_path, config) => ({
    data: {
      data: [
        {
          seconds: 60,
          requests: config?.params.group === 'vip' ? 9 : 3,
          input: 0,
          output: 0,
          total: 0,
        },
      ],
    },
  }))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={client}>
      <ModelQuotas name='a/b' selectedGroup='free' />
    </QueryClientProvider>
  )
  expect(await screen.findByText('Requests: 3')).toBeVisible()
  view.rerender(
    <QueryClientProvider client={client}>
      <ModelQuotas name='a/b' selectedGroup='vip' />
    </QueryClientProvider>
  )
  expect(await screen.findByText('Requests: 9')).toBeVisible()
  expect(api.get).toHaveBeenLastCalledWith('/api/user/rate_limit', {
    params: { model: 'a/b', group: 'vip' },
  })
  client.clear()
})

test('guests do not request account-specific model quotas', () => {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <ModelQuotas name='a/b' />
    </QueryClientProvider>
  )
  expect(api.get).not.toHaveBeenCalled()
  expect(screen.queryByText('Model quotas')).not.toBeInTheDocument()
  client.clear()
})
