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

import type { TelemetryStats } from '../../lib/model-telemetry'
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

function renderComponent(selectedModel = model, selectedGroup?: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <ModelDetailsArtificialAnalysis
        {...{ model: selectedModel, selectedGroup }}
      />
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

  expect(
    screen.getByRole('group', { name: 'Intelligence Index' })
  ).toHaveTextContent('70')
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

test('comparison charts contain wide model rows in a keyboard focusable scroll region', async () => {
  const longName =
    'A model name long enough to wrap without hiding its identity'
  mockEntry({
    ...entry,
    comparisons: [{ ...entry.comparisons[0], name: longName }],
  })
  renderComponent()

  const chart = await screen.findByRole('region', {
    name: 'Scrollable model comparison',
  })
  expect(chart).toHaveClass('overflow-x-auto', 'overscroll-x-contain')
  expect(chart).toHaveAttribute('tabindex', '0')
  const selectors = screen.getByRole('group', { name: 'Comparison metric' })
  expect(selectors).toHaveClass('max-w-full', 'min-w-0', 'flex-wrap')
  for (const button of within(selectors).getAllByRole('button')) {
    expect(button).toHaveClass('max-w-full', 'min-w-0', 'whitespace-normal')
  }
  expect(within(chart).getByText(longName)).toHaveClass('wrap-anywhere')
  chart.focus()
  expect(chart).toHaveFocus()
})

test('keyboard activation changes the comparison metric and category selection', async () => {
  mockEntry(entry)
  renderComponent()
  const priceButton = await screen.findByRole('button', {
    name: 'Input price (per 1M tokens)',
  })
  priceButton.focus()
  await userEvent.keyboard(' ')
  expect(priceButton).toHaveAttribute('aria-pressed', 'true')
  expect(
    screen.getByRole('button', { name: 'Intelligence Index' })
  ).toHaveAttribute('aria-pressed', 'false')

  const knowledgeButton = screen.getByRole('button', {
    name: /Knowledge & reasoning/,
  })
  knowledgeButton.focus()
  await userEvent.keyboard('{Enter}')
  expect(knowledgeButton).toHaveAttribute('aria-pressed', 'true')
  expect(within(screen.getByRole('table')).getByText('MMLU-Pro')).toBeVisible()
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

test('a model with Artificial Analysis disabled does not fetch or display cached benchmarks', async () => {
  mockEntry(entry)
  renderComponent({
    ...model,
    artificial_analysis_disabled: true,
  } as PricingModel)
  expect(api.get).not.toHaveBeenCalled()
  expect(
    screen.queryByRole('region', { name: 'Artificial Analysis' })
  ).not.toBeInTheDocument()
})

test('official input price is distinct from the actual site token price', async () => {
  mockEntry(entry)
  renderComponent({ ...model, model_ratio: 0.175, completion_ratio: 4 })
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  const card = screen.getByText(
    'Input price (per 1M tokens) (Official API)'
  ).parentElement
  expect(card).toHaveTextContent('$1.25')
  expect(card).toHaveTextContent(/\$0[.,]35/)
  expect(card).toHaveTextContent('(this site)')
  const footer = within(card as HTMLElement).getByText('(this site)', {
    exact: false,
  })
  expect(footer).toHaveClass('border-t')
  const speedCard = screen.getByText(
    'Median output speed (Official API)'
  ).parentElement
  expect(speedCard).toHaveTextContent('120')
  expect(speedCard).not.toHaveTextContent('(this site)')
})

test('free request-priced models show the site price with its actual billing unit', async () => {
  mockEntry(entry)
  renderComponent({ ...model, quota_type: 1, model_price: 0 })
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  for (const label of [
    'Input price (per 1M tokens)',
    'Output price (per 1M tokens)',
  ]) {
    const card = screen.getByRole('group', { name: label })
    expect(card).toHaveTextContent(/\$0.*Per request/)
    expect(card).toHaveTextContent('(this site)')
  }
})

test('P95 speed and first-token time appear beside the official metrics and only on the selected comparison row', async () => {
  mockEntry(entry)
  const empty = { '50': null, '75': null, '90': null, '95': null, '99': null }
  const metrics: TelemetryStats = {
    requests: 20,
    failed: 1,
    usage_requests: 19,
    prompt_tokens: 50,
    reasoning_tokens: 2,
    completion_tokens: 300,
    cache_read_tokens: 0,
    cache_observed: false,
    availability: 95,
    percentiles: {
      throughput_tps: { ...empty, '50': 20, '95': 35 },
      ttft_ms: { ...empty, '50': 100, '95': 400 },
      latency_ms: empty,
      end_to_end_ms: empty,
    },
  }
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <ModelDetailsArtificialAnalysis
        model={model}
        percentile='95'
        localMetrics={metrics}
      />
    </QueryClientProvider>
  )
  const speed = (await screen.findByText('Median output speed (Official API)'))
    .parentElement
  expect(speed).toHaveTextContent(/120.*35.0 t\/s.*P95/)
  expect(screen.queryByText(/Local measurements/)).not.toBeInTheDocument()
  expect(
    screen.getByText('Time to first token (Official API)').parentElement
  ).toHaveTextContent(/400ms.*P95/)
  for (const [metric, value] of [
    ['Output speed', '35.0 t/s'],
    ['Time to first token', '400ms'],
  ]) {
    await userEvent.click(screen.getByRole('button', { name: metric }))
    const rows = within(
      screen.getByRole('list', { name: 'Model comparison chart' })
    ).getAllByRole('listitem')
    const local = rows.filter((row) => row.textContent?.includes('P95'))
    expect(local).toHaveLength(1)
    expect(local[0]).toHaveTextContent('This model')
    expect(local[0]).toHaveTextContent(value)
  }
  client.clear()
})

test('official output price shows the real site price beneath it and only annotates the selected comparison', async () => {
  mockEntry(entry)
  renderComponent({ ...model, model_ratio: 0.175, completion_ratio: 4 })
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  const card = screen.getByText(
    'Output price (per 1M tokens) (Official API)'
  ).parentElement
  expect(card).toHaveTextContent('$10')
  expect(card).toHaveTextContent(/\$1[.,]4/)
  expect(card?.textContent).toMatch(/\$10.*\$1[.,]4/)
  await userEvent.click(
    screen.getByRole('button', { name: 'Output price (per 1M tokens)' })
  )
  const rows = within(
    screen.getByRole('list', { name: 'Model comparison chart' })
  ).getAllByRole('listitem')
  expect(
    rows.find((row) => row.textContent?.includes('This model'))
  ).toHaveTextContent(/\$1[.,]4/)
  expect(
    rows.filter((row) => row.textContent?.includes('(this site)'))
  ).toHaveLength(1)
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

test('site prices follow the selected group rather than a cheaper available group', async () => {
  mockEntry(entry)
  renderComponent(
    {
      ...model,
      model_ratio: 0.175,
      completion_ratio: 4,
      enable_groups: ['default', 'premium'],
      group_ratio: { default: 1, premium: 2 },
    },
    'premium'
  )
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(
    screen.getByText('Input price (per 1M tokens) (Official API)').parentElement
  ).toHaveTextContent(/\$0[.,]7/)
  expect(
    screen.getByText('Output price (per 1M tokens) (Official API)')
      .parentElement
  ).toHaveTextContent(/\$2[.,]8/)
})

test('context and release metadata are visible without opening a benchmark category', async () => {
  mockEntry({
    ...entry,
    data: {
      ...modelPayload,
      context_window: 128000,
      release_date: '2026-01-02',
    },
  })
  renderComponent()
  await screen.findByRole('heading', { name: 'Artificial Analysis' })
  expect(screen.getByText('Context window')).toBeVisible()
  expect(screen.getByText('2026-01-02')).toBeVisible()
})
