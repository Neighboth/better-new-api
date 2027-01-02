import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { ModelTelemetry, TelemetryStats } from '../../lib/model-telemetry'
import { ModelAvailabilitySection } from '../model-availability-section'
import { ModelDetailsContent } from '../model-details'
import { ModelDetailsActivity } from '../model-details-activity'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@visactor/vchart', () => ({
  ThemeManager: { setCurrentTheme: vi.fn() },
}))
vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))
vi.mock('@/lib/api', () => ({
  api: { get: vi.fn() },
  getStatus: vi.fn().mockRejectedValue(new Error('offline')),
}))

const stats: TelemetryStats = {
  requests: 4,
  failed: 1,
  usage_requests: 2,
  prompt_tokens: 30,
  reasoning_tokens: 5,
  completion_tokens: 15,
  cache_read_tokens: 0,
  cache_observed: false,
  availability: 75,
  percentiles: {
    throughput_tps: { '50': 20, '75': 25, '90': 30, '95': 35, '99': 40 },
    ttft_ms: { '50': 100, '75': 200, '90': 300, '95': 400, '99': 500 },
    latency_ms: { '50': 1000, '75': 2000, '90': 3000, '95': 4000, '99': 5000 },
    end_to_end_ms: {
      '50': 2000,
      '75': 3000,
      '90': 4000,
      '95': 5000,
      '99': 6000,
    },
  },
}
const hour = Math.floor(Date.now() / 3600000) * 3600
const telemetry: ModelTelemetry = {
  model: 'chat-a',
  total: stats,
  series: [{ ...stats, ts: hour }],
  providers: [{ ...stats, channel_id: 11, group: 'premium' }],
  incomplete: false,
  percentile_method: 'histogram_upper_bound_20pct',
  collection_scope: 'persisted_completed_hours_plus_current_process',
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

test('changing the shared percentile updates the model, matching provider, and Performance charts', async () => {
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url === '/api/model/telemetry' ? telemetry : null,
    },
  }))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const routeTree = createRootRoute({
    component: () => (
      <ModelDetailsContent
        model={{
          id: 1,
          model_name: 'chat-a',
          quota_type: 0,
          model_ratio: 1,
          completion_ratio: 1,
          enable_groups: ['premium'],
          artificial_analysis_disabled: true,
          channels: [
            {
              id: 11,
              name: 'Provider A',
              type: 1,
              group: 'premium',
              input_price: 1,
              output_price: 2,
              response_time: 1,
            },
          ],
        }}
        selectedGroup='premium'
        groupRatio={{ premium: 1 }}
        usableGroup={{ premium: { desc: 'Premium', ratio: 1 } }}
        endpointMap={{}}
        autoGroups={[]}
        priceRate={1}
        usdExchangeRate={1}
        tokenUnit='M'
      />
    ),
  })
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  expect(await screen.findAllByText('20.0 t/s')).toHaveLength(2)
  expect(api.get).toHaveBeenCalledWith('/api/model/telemetry', {
    params: { model: 'chat-a', group: 'premium', hours: 24 },
  })
  await userEvent.click(screen.getByRole('button', { name: 'P99' }))
  expect(screen.getByRole('button', { name: 'P99' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  expect(screen.getByRole('button', { name: 'P50' })).toHaveAttribute(
    'aria-pressed',
    'false'
  )
  expect(screen.getAllByText('40.0 t/s')).toHaveLength(2)
  expect(screen.getByText('5.00s')).toBeVisible()
  expect(screen.getByText('500ms')).toBeVisible()
  expect(screen.getByRole('tablist')).toHaveClass(
    'grid-cols-2',
    'sm:grid-cols-4'
  )
  await userEvent.click(screen.getByRole('tab', { name: 'Performance' }))
  const chart = screen.getByRole('region', { name: 'Throughput · P99' })
  await userEvent.click(within(chart).getByText('View chart data'))
  expect(within(chart).getByRole('cell', { name: '40 t/s' })).toBeVisible()
  expect(
    screen.getByRole('region', { name: 'End-to-end latency · P99' })
  ).toBeVisible()
})

test('idle local hours are fully available while official gaps and real failures remain visible', async () => {
  const now = Math.floor(Date.now() / 3600000) * 3600
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        provider_name: 'Example',
        current_status: 'unknown',
        series: [
          { ts: now - 7200, availability: 0 },
          { ts: now - 3600, availability: null },
          { ts: now, availability: 50 },
        ],
      },
    },
  })
  const client = new QueryClient({ defaultOptions: { queries: { gcTime: 0 } } })
  render(
    <QueryClientProvider client={client}>
      <ModelAvailabilitySection
        modelName='chat-a'
        provider='example'
        component='chat'
        telemetry={{
          ...telemetry,
          series: [
            { ...stats, ts: now - 7200 },
            { ...stats, ts: now - 3600, requests: 0, availability: 100 },
            { ...stats, ts: now },
          ],
        }}
      />
    </QueryClientProvider>
  )
  const status = await screen.findByText(/^unknown$/i)
  await userEvent.click(screen.getByText('View chart data'))
  const table = within(screen.getByRole('table'))
  expect(table.getByRole('cell', { name: '0%' })).toBeVisible()
  expect(table.getByRole('cell', { name: '50%' })).toBeVisible()
  expect(table.getAllByRole('cell', { name: '100%' })).toHaveLength(22)
  expect(table.getAllByRole('cell', { name: '75%' })).toHaveLength(2)
  expect(table.getAllByRole('cell', { name: '—' })).toHaveLength(22)
  expect(status).toHaveClass('text-muted-foreground')
})

test('Activity switches actual original token categories to requests and leaves missing hours unavailable', async () => {
  render(<ModelDetailsActivity telemetry={telemetry} />)
  let chart = screen.getByRole('region', { name: 'Token activity' })
  await userEvent.click(within(chart).getByText('View chart data'))
  expect(within(chart).getByRole('cell', { name: '30' })).toBeVisible()
  expect(within(chart).getByRole('cell', { name: '5' })).toBeVisible()
  expect(within(chart).getByRole('cell', { name: '15' })).toBeVisible()
  expect(within(chart).getAllByRole('cell', { name: '—' })).toHaveLength(69)
  expect(screen.getByText('Usage reported for 2 of 4 requests')).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: 'Requests' }))
  expect(screen.getByRole('button', { name: 'Requests' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  chart = screen.getByRole('region', { name: 'Request activity' })
  expect(within(chart).getByRole('cell', { name: '4' })).toBeVisible()
  expect(within(chart).getAllByRole('cell', { name: '—' })).toHaveLength(23)
})

test('Activity without reported usage does not fabricate zero tokens', () => {
  render(
    <ModelDetailsActivity
      telemetry={{
        ...telemetry,
        series: [{ ...stats, usage_requests: 0, ts: hour }],
      }}
    />
  )
  const tokens = within(screen.getByRole('region', { name: 'Token activity' }))
  expect(tokens.getByText('No measurements available')).toBeVisible()
  expect(tokens.queryByRole('table')).not.toBeInTheDocument()
  expect(
    screen.getByRole('region', { name: 'Request error rate' })
  ).toHaveTextContent('25%')
  expect(
    screen.queryByRole('region', { name: 'Cache read tokens' })
  ).not.toBeInTheDocument()
})
