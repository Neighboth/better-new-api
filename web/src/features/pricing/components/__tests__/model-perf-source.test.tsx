import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'

import { ModelPerfSparkline, ModelPerfStatsRow } from '../model-perf-badge'

const channels = [
  {
    id: 11,
    name: 'shared-channel',
    type: 1,
    group: 'default',
    input_price: 1,
    output_price: 1,
    ttft: 0.1,
    response_time: 5,
    tps: 999,
  },
]

afterEach(cleanup)

test('model measurements are never replaced with a faster unrelated channel probe', () => {
  render(
    <ModelPerfStatsRow
      perf={{ avg_latency_ms: 2000, avg_tps: 20, success_rate: 90 }}
      channels={channels}
    />
  )
  expect(screen.getByText('2.00s')).toBeVisible()
  expect(screen.getByText('20.0t/s')).toBeVisible()
})

test('idle models show healthy availability without borrowing channel speed', () => {
  render(<ModelPerfStatsRow perf={undefined} channels={channels} />)
  expect(screen.getByText('Lat.').parentElement).toHaveTextContent('Lat.-')
  expect(screen.getByText('TPS').parentElement).toHaveTextContent('TPS-')
  expect(screen.queryByText('999.0t/s')).not.toBeInTheDocument()
  expect(screen.getByText('Status').parentElement).toHaveTextContent(
    'Status100.00%'
  )
})

test('idle model hours are green while their tooltips disclose no requests', () => {
  const view = render(<ModelPerfSparkline perf={undefined} />)
  const bars = view.container.querySelectorAll('[title]')
  expect(bars).toHaveLength(24)
  for (const bar of bars) {
    expect(bar).toHaveClass('bg-emerald-500')
    expect(bar).toHaveAttribute(
      'title',
      expect.stringContaining('No requests in this hour')
    )
  }
})
