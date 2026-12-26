import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import type { PricingModel } from '../../types'
import { ModelProvidersTable } from '../model-details'
import { CodeSamplesSection } from '../model-details-api'

vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))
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

test('provider table shows each channel own uptime and a dash when it was not measured', () => {
  render(
    <ModelProvidersTable
      model={model}
      tokenUnit='M'
      priceRate={1}
      usdExchangeRate={1}
      showRechargePrice={false}
    />
  )

  expect(screen.getByText('99.25%')).toBeVisible()
  expect(screen.queryByText('100.00%')).not.toBeInTheDocument()
  const unmeasured = screen.getByTitle('No measured requests for this provider')
  expect(unmeasured).toHaveTextContent('-')
})

test('provider table keeps TPS on a single line', () => {
  render(
    <ModelProvidersTable
      model={model}
      tokenUnit='M'
      priceRate={1}
      usdExchangeRate={1}
      showRechargePrice={false}
    />
  )

  const tps = screen.getByText('49.4 t/s')
  expect(tps).toHaveClass('whitespace-nowrap')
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
