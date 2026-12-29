import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { PricingModel } from '../../types'
import { ModelDetailsArtificialAnalysis } from '../model-details-artificial-analysis'

const { getLobeIconMock } = vi.hoisted(() => ({
  getLobeIconMock: vi.fn((_name: string, _size?: number) => null),
}))

vi.mock('@/lib/lobe-icon', () => ({
  getLobeIcon: getLobeIconMock,
}))
vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

const model: PricingModel = {
  id: 1,
  model_name: 'gpt-5',
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 1,
  enable_groups: ['default'],
}

const modelPayload = {
  id: 'uuid-gpt-5',
  slug: 'gpt-5',
  name: 'GPT-5',
  creator: 'OpenAI',
  evaluations: {
    artificial_analysis_intelligence_index: 70,
    artificial_analysis_coding_index: 64,
    artificial_analysis_math_index: 68,
    artificial_analysis_agentic_index: 55,
    mmlu_pro: 88,
    gpqa: 82.4,
    livecodebench: 72.1,
    aime_25: 90,
    tau2_bench: 45,
  },
  pricing: {
    price_1m_input_tokens: 1.25,
    price_1m_output_tokens: 10,
  },
  median: {
    median_output_tokens_per_second: 120,
    median_time_to_first_token_seconds: 0.5,
  },
}

const entry = {
  external_id: 'gpt-5',
  slug: 'gpt-5',
  name: 'GPT-5',
  creator: 'OpenAI',
  updated_at: 1700000000,
  rank: 2,
  ranked_models: 10,
  data: modelPayload,
  comparisons: [
    {
      external_id: 'claude-opus-5',
      slug: 'claude-opus-5',
      name: 'Claude Opus 5',
      creator: 'Anthropic',
      metrics: {
        'evaluations.artificial_analysis_intelligence_index': 85,
        'evaluations.artificial_analysis_coding_index': 80,
        'pricing.price_1m_input_tokens': 5,
        'median.median_output_tokens_per_second': 90,
      },
    },
    {
      external_id: 'gemini-5',
      slug: 'gemini-5',
      name: 'Gemini 5',
      creator: 'Google',
      metrics: {
        'evaluations.artificial_analysis_intelligence_index': 75,
        'evaluations.artificial_analysis_coding_index': 70,
        'pricing.price_1m_input_tokens': 2,
        'pricing.price_1m_output_tokens': 12,
        'median.median_output_tokens_per_second': 150,
        'median.median_time_to_first_token_seconds': 0.3,
      },
    },
  ],
}

function renderComponent() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ModelDetailsArtificialAnalysis model={model} />
    </QueryClientProvider>
  )
}

function mockEntry(value: unknown) {
  vi.mocked(api.get).mockResolvedValue({
    data: { success: true, data: value },
  })
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

test('model panel renders KPI highlights, charts, comparison logos and category tables', async () => {
  mockEntry(entry)
  const { container } = renderComponent()

  expect(
    await screen.findByRole('heading', { name: 'Artificial Analysis' })
  ).toBeVisible()
  const link = screen.getByRole('link', {
    name: /View on Artificial Analysis/,
  })
  expect(link).toHaveAttribute(
    'href',
    'https://artificialanalysis.ai/models/gpt-5'
  )
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', 'noreferrer noopener')

  const intelligenceLabel = screen
    .getAllByText('Intelligence Index')
    .find((node) => node.closest('.bg-background\\/60') !== null)
  expect(intelligenceLabel?.parentElement).toHaveTextContent('70')
  expect(screen.getByText(/Rank #/)).toBeVisible()
  expect(screen.getByText('$1.25')).toBeVisible()

  expect(screen.getByLabelText('Benchmark overview chart')).toBeVisible()
  expect(
    screen.getByRole('img', { name: 'Capability profile radar chart' })
  ).toBeVisible()

  const comparisonList = screen.getByRole('list', {
    name: 'Model comparison chart',
  })
  const rows = within(comparisonList).getAllByRole('listitem')
  expect(rows).toHaveLength(3)
  expect(rows[0]).toHaveTextContent('Claude Opus 5')
  expect(rows[2]).toHaveTextContent('GPT-5')
  expect(rows[2]).toHaveTextContent('This model')
  expect(getLobeIconMock).toHaveBeenCalledWith('OpenAI.Avatar', 28)
  expect(getLobeIconMock).toHaveBeenCalledWith('Anthropic.Avatar', 18)
  expect(getLobeIconMock).toHaveBeenCalledWith('Google.Avatar', 18)
  expect(getLobeIconMock).toHaveBeenCalledWith('OpenAI.Avatar', 18)

  const table = container.querySelector('table')
  expect(table).not.toBeNull()
  expect(
    within(table as HTMLElement).queryByText('MMLU-Pro')
  ).not.toBeInTheDocument()
  await userEvent.click(
    screen.getByRole('button', { name: /Knowledge & reasoning/ })
  )
  expect(within(table as HTMLElement).getByText('MMLU-Pro')).toBeVisible()
  expect(within(table as HTMLElement).getByText('GPQA Diamond')).toBeVisible()
  expect(table?.querySelector('caption')).toHaveTextContent(
    'Knowledge & reasoning'
  )
})

test('comparison metric buttons re-sort rows and mark the selected metric as pressed', async () => {
  mockEntry(entry)
  renderComponent()
  const comparisonList = await screen.findByRole('list', {
    name: 'Model comparison chart',
  })
  const priceButton = screen.getByRole('button', {
    name: 'Input price (per 1M tokens)',
  })
  expect(priceButton).toHaveAttribute('aria-pressed', 'false')
  await userEvent.click(priceButton)
  expect(priceButton).toHaveAttribute('aria-pressed', 'true')
  const rows = within(comparisonList).getAllByRole('listitem')
  expect(rows[0]).toHaveTextContent('GPT-5')
  expect(rows[1]).toHaveTextContent('Gemini 5')
  expect(rows[2]).toHaveTextContent('Claude Opus 5')
})

test('category table expands and collapses metrics beyond twelve rows', async () => {
  const evaluations: Record<string, number> = {}
  for (let index = 1; index <= 13; index++) {
    evaluations[`custom_metric_${index}`] = index
  }
  mockEntry({
    external_id: 'custom',
    slug: 'custom',
    name: 'Custom',
    creator: 'Acme',
    data: { evaluations },
    comparisons: [],
  })
  renderComponent()
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(screen.getByText('Custom metric 12')).toBeVisible()
  expect(screen.queryByText('Custom metric 13')).not.toBeInTheDocument()
  await userEvent.click(
    screen.getByRole('button', { name: 'Show all metrics' })
  )
  expect(screen.getByText('Custom metric 13')).toBeVisible()
  await userEvent.click(
    screen.getByRole('button', { name: 'Show fewer metrics' })
  )
  expect(screen.queryByText('Custom metric 13')).not.toBeInTheDocument()
})

test('missing comparison data shows a localized note instead of a fake chart', async () => {
  mockEntry({ ...entry, comparisons: [] })
  renderComponent()
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(
    screen.getByText('No comparison models are available for this model yet.')
  ).toBeVisible()
  expect(
    screen.queryByRole('list', { name: 'Model comparison chart' })
  ).not.toBeInTheDocument()
})

test('upstream HTML strings are rendered as escaped text and never as markup', async () => {
  mockEntry({
    external_id: 'empty',
    slug: 'empty',
    name: 'Empty',
    creator: 'Acme',
    data: { evaluations: { note: '<img src=x onerror=alert(1)>' } },
    comparisons: [],
  })
  const { container } = renderComponent()
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(screen.getByText('<img src=x onerror=alert(1)>')).toBeVisible()
  expect(container.querySelector('img')).toBeNull()
})

test('entry without metrics shows the empty benchmark state', async () => {
  mockEntry({
    external_id: 'empty',
    slug: 'empty',
    name: 'Empty',
    creator: 'Acme',
    data: { id: 'empty', name: 'Empty' },
    comparisons: [],
  })
  renderComponent()
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(
    screen.getByText('No benchmark metrics are available for this model yet.')
  ).toBeVisible()
})

test('unmatched model hides the Artificial Analysis section', async () => {
  mockEntry(null)
  renderComponent()
  await waitFor(() => expect(api.get).toHaveBeenCalledTimes(1))
  expect(
    screen.queryByRole('heading', { name: 'Artificial Analysis' })
  ).not.toBeInTheDocument()
})

test('load failure shows an error state whose retry button fetches again', async () => {
  vi.mocked(api.get)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ data: { success: true, data: null } })
  renderComponent()
  expect(
    await screen.findByText('Artificial Analysis data could not be loaded.')
  ).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: /Retry/ }))
  await waitFor(() => expect(api.get).toHaveBeenCalledTimes(2))
  await waitFor(() =>
    expect(
      screen.queryByText('Artificial Analysis data could not be loaded.')
    ).not.toBeInTheDocument()
  )
})
