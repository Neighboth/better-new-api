import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import type { ModelRanking } from '../../types'
import { ModelsSection } from '../models-section'

vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@/lib/vchart', () => ({ VCHART_OPTION: {} }))
vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => (
    <a href='/pricing'>{children}</a>
  ),
}))
vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ themeReady: false }),
}))
afterEach(cleanup)

const rows: ModelRanking[] = [
  {
    rank: 1,
    model_name: 'large',
    vendor: 'East',
    category: 'all',
    total_tokens: 600,
    requests: 2,
    avg_tokens: 300,
    total_quota: 10,
    share: 0.6,
    growth_pct: 100,
  },
  {
    rank: 2,
    previous_rank: 1,
    model_name: 'light',
    vendor: 'West',
    category: 'all',
    total_tokens: 300,
    requests: 10,
    avg_tokens: 30,
    total_quota: 20,
    share: 0.3,
    growth_pct: -20,
  },
]

function show(models = rows) {
  render(
    <ModelsSection
      rows={models}
      period='week'
      history={{
        buckets: 1,
        points: [],
        models: [
          { name: 'large', vendor: 'East', total: 600 },
          { name: 'light', vendor: 'West', total: 300 },
          { name: 'Others', vendor: 'Various', total: 100 },
        ],
      }}
    />
  )
}

it('includes the long tail in the weekly total and distinguishes missing previous usage from 100% growth', () => {
  show()
  expect(
    screen.getByText('Daily token usage by model over the last 7 days')
  ).toBeVisible()
  expect(screen.getByText('1.0K')).toBeVisible()
  expect(screen.getByText('New')).toBeVisible()
  expect(screen.getByText('60.0%')).toBeVisible()
  expect(screen.queryByText('↑100%')).not.toBeInTheDocument()
})

it('changes the ranking metric and filters by model or vendor without mutating token order or totals', () => {
  show()
  const requests = screen.getByRole('button', { name: 'Requests' })
  fireEvent.click(requests)
  expect(requests).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('light')
  fireEvent.click(screen.getByRole('button', { name: 'avg/request' }))
  expect(screen.getAllByRole('listitem')[0]).toHaveTextContent('large')
  const input = screen.getByRole('searchbox')
  fireEvent.change(input, { target: { value: 'weST' } })
  expect(screen.queryByText('large')).not.toBeInTheDocument()
  expect(screen.getByText('light')).toBeVisible()
  fireEvent.change(input, { target: { value: 'absent' } })
  expect(screen.getByText('No models match the selected filters')).toBeVisible()
  expect(screen.getByText('1.0K')).toBeVisible()
})

it('searches beyond the first page and preserves the global rank when narrowing results', () => {
  const many = Array.from({ length: 21 }, (_, index) => ({
    ...rows[0],
    model_name: `model-${index + 1}`,
    rank: index + 1,
  }))
  show(many)
  expect(screen.queryByText('model-21')).not.toBeInTheDocument()
  const search = screen.getByRole('searchbox')
  fireEvent.change(search, { target: { value: 'model-21' } })
  expect(screen.getByRole('listitem')).toHaveTextContent('21.')
  fireEvent.change(search, { target: { value: '' } })
  fireEvent.click(screen.getByRole('button', { name: /See more/ }))
  expect(screen.getByText('model-21')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: /See more/ })
  ).not.toBeInTheDocument()
})
