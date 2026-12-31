import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SORT_OPTIONS } from '../../constants'
import { sortModels } from '../../lib/filters'
import { usePricingData } from '../use-pricing-data'

vi.mock('@/lib/api', () => ({
  api: { get: vi.fn() },
  getStatus: vi.fn().mockResolvedValue(null),
}))

function deferred() {
  let resolve!: (value: unknown) => void
  let reject!: (reason: Error) => void
  const promise = new Promise((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

const pricing = {
  data: {
    success: true,
    data: ['mistral', 'glm', 'deepseek'].map((model_name, index) => ({
      id: index + 1,
      model_name,
      quota_type: 0,
      model_ratio: 1,
      completion_ratio: 1,
      enable_groups: [],
    })),
    vendors: [],
  },
}
const rankings = {
  data: {
    success: true,
    data: { models: [{ model_name: 'deepseek', rank: 1 }] },
  },
}

function Catalog() {
  const result = usePricingData()
  if (result.isLoading) return <div role='status'>Loading</div>
  return (
    <ol>
      {sortModels(result.models, SORT_OPTIONS.POPULARITY).map((model) => (
        <li key={model.model_name}>{model.model_name}</li>
      ))}
    </ol>
  )
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
  localStorage.clear()
})

test('pricing arriving first keeps the initial catalog hidden until popularity is known', async () => {
  const rankingResponse = deferred()
  vi.mocked(api.get).mockImplementation((url) => {
    if (url === '/api/pricing') return Promise.resolve(pricing)
    return rankingResponse.promise as ReturnType<typeof api.get>
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Catalog />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(client.getQueryState(['pricing'])?.status).toBe('success')
  )
  expect(screen.queryAllByRole('listitem')).toHaveLength(0)
  expect(screen.getByRole('status')).toBeVisible()

  await act(async () => rankingResponse.resolve(rankings))
  await waitFor(() =>
    expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('deepseek')
  )
  client.clear()
})

test('rankings arriving first show the same popularity order on the first visible catalog', async () => {
  const pricingResponse = deferred()
  vi.mocked(api.get).mockImplementation((url) => {
    if (url === '/api/pricing') {
      return pricingResponse.promise as ReturnType<typeof api.get>
    }
    return Promise.resolve(rankings)
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Catalog />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(client.getQueryState(['pricing-rankings'])?.status).toBe('success')
  )
  expect(screen.queryAllByRole('listitem')).toHaveLength(0)
  await act(async () => pricingResponse.resolve(pricing))
  await waitFor(() =>
    expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('deepseek')
  )
  client.clear()
})

test('a failed popularity request releases the catalog with a deterministic fallback', async () => {
  const rankingResponse = deferred()
  vi.mocked(api.get).mockImplementation((url) => {
    if (url === '/api/pricing') return Promise.resolve(pricing)
    return rankingResponse.promise as ReturnType<typeof api.get>
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Catalog />
    </QueryClientProvider>
  )
  await act(async () => rankingResponse.reject(new Error('offline')))
  await waitFor(() =>
    expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('mistral')
  )
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  client.clear()
})

test('empty popularity results use stable catalog IDs without waiting forever', async () => {
  vi.mocked(api.get).mockImplementation((url) =>
    Promise.resolve(
      url === '/api/pricing'
        ? pricing
        : {
            data: { success: true, data: { models: [] } },
          }
    )
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Catalog />
    </QueryClientProvider>
  )
  await waitFor(() => expect(screen.getAllByRole('listitem')).toHaveLength(3))
  expect(
    screen.getAllByRole('listitem').map((item) => item.textContent)
  ).toEqual(['mistral', 'glm', 'deepseek'])
  client.clear()
})

test('a background popularity refresh keeps the cached catalog visible', async () => {
  const response = deferred()
  vi.mocked(api.get).mockImplementation((url) => {
    if (url === '/api/pricing') return Promise.resolve(pricing)
    return response.promise as ReturnType<typeof api.get>
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(['pricing'], pricing.data)
  client.setQueryData(['pricing-rankings'], rankings.data)
  render(
    <QueryClientProvider client={client}>
      <Catalog />
    </QueryClientProvider>
  )
  act(() => {
    void client.invalidateQueries({ queryKey: ['pricing-rankings'] })
  })
  await waitFor(() =>
    expect(client.getQueryState(['pricing-rankings'])?.fetchStatus).toBe(
      'fetching'
    )
  )
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('deepseek')
  await act(async () => response.resolve(rankings))
  client.clear()
})
