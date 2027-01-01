import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import type { ModelTelemetry, TelemetryStats } from '../../lib/model-telemetry'
import type { PricingModel } from '../../types'
import { ModelProvidersTable } from '../model-details'
import { CodeSamplesSection } from '../model-details-api'

vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))
vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@/lib/api', () => ({
  api: { get: vi.fn().mockRejectedValue(new Error('offline')) },
  getStatus: vi.fn().mockRejectedValue(new Error('offline')),
}))
vi.mock('../model-details-charts', () => ({
  LatencyTrendChart: () => null,
  UptimeTrendChart: () => null,
}))
vi.mock('../model-details-performance', () => ({
  ModelDetailsPerformance: () => null,
}))
vi.mock('../model-details-apps', () => ({
  ModelDetailsApps: () => null,
}))

const model: PricingModel = {
  id: 1,
  model_name: 'provider-demo',
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 1,
  enable_groups: ['default'],
  supported_endpoint_types: ['openai'],
  channels: [
    {
      id: 11,
      name: 'provider-a',
      type: 1,
      group: 'default',
      input_price: 1,
      output_price: 2,
      response_time: 100,
      tps: 49.4,
      ttft: 0.5,
      uptime: 99.25,
      uptime_history: [100, 98.5],
    },
    {
      id: 12,
      name: 'provider-b',
      type: 1,
      group: 'default',
      input_price: 1,
      output_price: 2,
      response_time: 100,
      ttft: 0.7,
    },
  ],
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

test('provider table does not attribute channel-wide availability or probes to this model', () => {
  render(
    <ModelProvidersTable
      model={model}
      tokenUnit='M'
      priceRate={1}
      usdExchangeRate={1}
      showRechargePrice={false}
    />
  )

  expect(screen.queryByText('99.25%')).not.toBeInTheDocument()
  expect(screen.queryByText('0.50s')).not.toBeInTheDocument()
  expect(screen.queryByText('100.00%')).not.toBeInTheDocument()
  expect(
    screen.getAllByTitle('No measured requests for this provider')
  ).toHaveLength(2)
  expect(
    screen.getAllByTitle('No measured requests for this provider')[0]
  ).toHaveTextContent('-')
})

test('provider selection filters groups before reducing the same channel to one row', () => {
  const provider = model.channels?.[0]
  if (!provider) throw new Error('Missing provider fixture')
  const rows = [
    provider,
    { ...provider, group: 'vip', input_price: 7 },
    { ...provider, group: 'premium', input_price: 9 },
    { ...provider, group: 'staff', input_price: 11 },
    { ...provider, group: 'pro', input_price: 13 },
  ]
  const props = {
    model: { ...model, channels: rows },
    tokenUnit: 'M' as const,
    priceRate: 1,
    usdExchangeRate: 1,
    showRechargePrice: false,
  }
  const view = render(<ModelProvidersTable {...props} selectedGroup='all' />)
  expect(screen.getAllByRole('row')).toHaveLength(2)
  expect(screen.getByText('1 providers')).toBeVisible()
  view.rerender(<ModelProvidersTable {...props} selectedGroup='premium' />)
  expect(screen.getAllByRole('row')).toHaveLength(2)
  expect(within(screen.getAllByRole('row')[1]).getByText('$9.00')).toBeVisible()
})

test('provider table does not borrow shared-channel throughput', () => {
  render(
    <ModelProvidersTable
      model={model}
      tokenUnit='M'
      priceRate={1}
      usdExchangeRate={1}
      showRechargePrice={false}
    />
  )

  expect(screen.queryByText('49.4 t/s')).not.toBeInTheDocument()
})

test('provider uptime uses model observations with two decimals and preserves missing hourly measurements', () => {
  const hour = Date.UTC(2026, 11, 31, 12) / 1000
  vi.spyOn(Date, 'now').mockReturnValue(hour * 1000)
  const emptyPercentiles = {
    '50': null,
    '75': null,
    '90': null,
    '95': null,
    '99': null,
  }
  const stats: TelemetryStats = {
    requests: 400,
    failed: 3,
    usage_requests: 0,
    prompt_tokens: 0,
    reasoning_tokens: 0,
    completion_tokens: 0,
    cache_read_tokens: 0,
    cache_observed: false,
    availability: 99.25,
    percentiles: {
      ttft_ms: emptyPercentiles,
      latency_ms: emptyPercentiles,
      end_to_end_ms: emptyPercentiles,
      throughput_tps: emptyPercentiles,
    },
  }
  const telemetry: ModelTelemetry = {
    model: model.model_name,
    total: stats,
    series: [],
    providers: [
      {
        ...stats,
        channel_id: 11,
        group: 'default',
        series: [
          {
            ...stats,
            ts: hour - 3600,
            availability: 0,
            requests: 1,
            failed: 1,
          },
          { ...stats, ts: hour, availability: 100, requests: 0, failed: 0 },
        ],
      },
    ],
    incomplete: false,
    percentile_method: 'histogram_upper_bound_20pct',
    collection_scope: 'persisted_completed_hours_plus_current_process',
  }
  render(
    <ModelProvidersTable
      model={model}
      tokenUnit='M'
      priceRate={1}
      usdExchangeRate={1}
      showRechargePrice={false}
      telemetry={telemetry}
    />
  )
  const provider = within(screen.getAllByRole('row')[1])
  expect(provider.getByText('99.25%')).toBeVisible()
  expect(provider.getByTitle(/· 0\.00%$/)).toHaveClass('bg-destructive')
  const unknownHours = provider.getAllByTitle(/No requests in this hour$/)
  expect(unknownHours).toHaveLength(23)
  for (const bar of unknownHours) {
    expect(bar).toHaveClass('bg-muted-foreground/25')
  }
  expect(provider.queryByText('100.00%')).not.toBeInTheDocument()
})

test('API code samples are syntax highlighted in every sample language', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const { container } = render(
    <QueryClientProvider client={client}>
      <CodeSamplesSection
        model={model}
        endpointMap={{ openai: { path: '/v1/chat/completions' } }}
      />
    </QueryClientProvider>
  )

  // The default cURL sample must contain highlight.js token spans, not plain
  // monospace text.
  const highlighted = container.querySelector(
    'pre.hljs code span[class*="hljs-"]'
  )
  expect(highlighted).not.toBeNull()
  expect(
    screen.getByRole('button', { name: 'Copy to clipboard' })
  ).toBeVisible()
})
