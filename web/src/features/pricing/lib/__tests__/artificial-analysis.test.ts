import { describe, expect, it } from 'vitest'

import {
  buildArtificialAnalysisComparisonOptions,
  buildArtificialAnalysisHighlights,
  buildArtificialAnalysisRadar,
  buildArtificialAnalysisReport,
  buildArtificialAnalysisSections,
  formatMetricValue,
  getArtificialAnalysisCreatorIcon,
  humanizeMetricKey,
} from '../artificial-analysis'

const modelPayload = {
  id: 'uuid-gpt-5',
  slug: 'gpt-5',
  name: 'GPT-5',
  creator: 'OpenAI',
  release_date: '2025-08-07',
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
    tier: 'standard',
  },
  median: {
    median_output_tokens_per_second: 120,
    median_time_to_first_token_seconds: 0.5,
  },
}

describe('Artificial Analysis payload sections', () => {
  it('turns benchmark numbers and strings into localized map rows and skips identifiers', () => {
    const sections = buildArtificialAnalysisSections({
      id: 'gpt-5',
      slug: 'gpt-5',
      name: 'GPT-5',
      creator: 'OpenAI',
      evaluations: {
        artificial_analysis_intelligence_index: 70.5,
        mmlu_pro: 88,
      },
      pricing: {
        price_1m_input_tokens: 1.25,
        tier: 'standard',
      },
    })

    expect(sections.map((section) => section.key)).toEqual([
      'evaluations',
      'pricing',
    ])
    expect(sections[0].rows).toEqual([
      {
        key: 'evaluations.artificial_analysis_intelligence_index',
        labelKey: 'Intelligence Index',
        value: 70.5,
        category: 'indices',
        kind: 'score',
        normalizedKey: 'artificial_analysis_intelligence_index',
        definitionId: 'intelligence_index',
      },
      {
        key: 'evaluations.mmlu_pro',
        labelKey: 'MMLU-Pro',
        value: 88,
        category: 'knowledge',
        kind: 'score',
        normalizedKey: 'mmlu_pro',
        definitionId: 'mmlu_pro',
      },
    ])
    expect(sections[1].rows).toHaveLength(1)
    expect(sections[1].rows[0]).toMatchObject({
      key: 'pricing.price_1m_input_tokens',
      labelKey: 'Input price (per 1M tokens)',
      value: 1.25,
      kind: 'price',
    })
  })

  it('extracts named rows from arrays of benchmark objects and deep payloads', () => {
    const sections = buildArtificialAnalysisSections({
      evaluations: [
        { name: 'GPQA Diamond', score: 84.2 },
        { name: 'LiveCodeBench', value: 72.1 },
      ],
      performance_v3: {
        by_workload: [{ name: 'Coding', mean_output_tokens_per_second: 115.5 }],
      },
    })

    expect(sections[0].rows).toContainEqual(
      expect.objectContaining({
        key: 'evaluations.GPQA Diamond',
        labelKey: 'GPQA Diamond',
        category: 'knowledge',
        value: 84.2,
      })
    )
    expect(sections[0].rows).toContainEqual(
      expect.objectContaining({
        key: 'evaluations.LiveCodeBench',
        labelKey: 'LiveCodeBench',
        category: 'coding',
        value: 72.1,
      })
    )
    expect(sections[1].rows).toContainEqual(
      expect.objectContaining({
        value: 115.5,
        labelKey: 'Mean output speed',
        category: 'speed',
      })
    )
  })

  it('keeps unknown metrics as a safe humanized fallback instead of dropping them', () => {
    const sections = buildArtificialAnalysisSections({
      evaluations: { custom_vendor_score: 42, web_page: '<b>x</b>' },
    })
    expect(sections[0].rows).toContainEqual(
      expect.objectContaining({
        key: 'evaluations.custom_vendor_score',
        labelKey: 'Custom vendor score',
        value: 42,
        category: 'other',
      })
    )
    expect(sections[0].rows).toContainEqual(
      expect.objectContaining({
        labelKey: 'Web page',
        value: '<b>x</b>',
        kind: 'text',
      })
    )
    expect(humanizeMetricKey('evaluations.livecodebench')).toBe('Livecodebench')
  })

  it('returns no sections for a missing or non-object payload', () => {
    expect(buildArtificialAnalysisSections(null)).toEqual([])
    expect(buildArtificialAnalysisSections('text')).toEqual([])
    expect(buildArtificialAnalysisSections([])).toEqual([])
  })
})

describe('Artificial Analysis report, highlights and formatting', () => {
  it('groups metrics into benchmark categories and adds context metadata', () => {
    const report = buildArtificialAnalysisReport(modelPayload)
    expect(report.hasData).toBe(true)
    expect(report.categories.map((category) => category.id)).toEqual([
      'indices',
      'knowledge',
      'coding',
      'math',
      'agentic',
      'speed',
      'price',
      'context',
    ])
    const context = report.categories.find(
      (category) => category.id === 'context'
    )
    expect(context?.rows).toContainEqual(
      expect.objectContaining({
        labelKey: 'Release date',
        value: '2025-08-07',
      })
    )
    const indices = report.categories.find(
      (category) => category.id === 'indices'
    )
    expect(indices?.rows.map((row) => row.labelKey)).toEqual([
      'Intelligence Index',
      'Coding Index',
      'Math Index',
      'Agentic Index',
    ])
  })

  it('builds headline highlights in index and efficiency order', () => {
    const highlights = buildArtificialAnalysisHighlights({
      evaluations: {
        artificial_analysis_intelligence_index: 70,
        artificial_analysis_coding_index: 64,
      },
      pricing: {
        price_1m_input_tokens: 4,
        price_1m_output_tokens: 20,
      },
      performance_v3: {
        mean_output_tokens_per_second: 115.5,
        time_per_task_seconds: 1675.8,
      },
    })

    expect(highlights.map((item) => item.labelKey)).toEqual([
      'Intelligence Index',
      'Coding Index',
      'Mean output speed',
      'Time per task',
      'Input price (per 1M tokens)',
      'Output price (per 1M tokens)',
    ])
    expect(highlights.map((item) => item.group)).toEqual([
      'index',
      'index',
      'efficiency',
      'efficiency',
      'efficiency',
      'efficiency',
    ])
    expect(formatMetricValue(4, 'pricing.price_1m_input_tokens')).toBe('$4.00')
    expect(
      formatMetricValue(115.5, 'performance_v3.mean_output_tokens_per_second')
    ).toBe('115.5 tok/s')
    expect(formatMetricValue(400000, 'context_window_tokens')).toBe('400K')
  })

  it('localizes boolean values and decimal formatting through injected translator and locale', () => {
    const t = (key: string) => `tx:${key}`
    expect(formatMetricValue(true, '', { t })).toBe('tx:Yes')
    expect(formatMetricValue(false, '', { t })).toBe('tx:No')
    expect(
      formatMetricValue(1675.8, 'time_per_task_seconds', {
        locale: 'de-DE',
      })
    ).toBe('1.675,8 s')
  })
})

describe('Artificial Analysis comparisons and radar', () => {
  const comparisons = [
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
    {
      external_id: 'no-metrics',
      name: 'No Metrics',
      creator: 'Unknown',
      metrics: {},
    },
  ]

  it('builds comparison options with current model, logos and direction-aware sorting', () => {
    const report = buildArtificialAnalysisReport(modelPayload)
    const options = buildArtificialAnalysisComparisonOptions(
      report,
      { name: 'GPT-5', creator: 'OpenAI', slug: 'gpt-5' },
      comparisons
    )
    expect(options.map((option) => option.id)).toEqual([
      'intelligence_index',
      'coding_index',
      'output_speed',
      'time_to_first_token',
      'input_price',
      'output_price',
    ])
    const intelligence = options.find(
      (option) => option.id === 'intelligence_index'
    )
    expect(intelligence?.rows.map((row) => row.name)).toEqual([
      'Claude Opus 5',
      'Gemini 5',
      'GPT-5',
    ])
    expect(intelligence?.rows.map((row) => row.iconName)).toEqual([
      'Anthropic',
      'Google',
      'OpenAI',
    ])
    expect(intelligence?.rows[2].isCurrent).toBe(true)
    expect(intelligence?.bestValue).toBe(85)

    const inputPrice = options.find((option) => option.id === 'input_price')
    expect(inputPrice?.lowerIsBetter).toBe(true)
    expect(inputPrice?.rows.map((row) => row.name)).toEqual([
      'GPT-5',
      'Gemini 5',
      'Claude Opus 5',
    ])
    expect(inputPrice?.bestValue).toBe(1.25)
  })

  it('omits comparison options when no comparison model shares a metric', () => {
    const report = buildArtificialAnalysisReport(modelPayload)
    expect(
      buildArtificialAnalysisComparisonOptions(
        report,
        { name: 'GPT-5', creator: 'OpenAI' },
        []
      )
    ).toEqual([])
    expect(
      buildArtificialAnalysisComparisonOptions(
        report,
        { name: 'GPT-5', creator: 'OpenAI' },
        [{ external_id: 'x', name: 'X', metrics: {} }]
      )
    ).toEqual([])
  })

  it('builds radar axes only when three or more index scores exist and adds comparison medians', () => {
    const report = buildArtificialAnalysisReport(modelPayload)
    const radar = buildArtificialAnalysisRadar(report, comparisons)
    expect(radar?.axes.map((axis) => axis.id)).toEqual([
      'intelligence_index',
      'coding_index',
      'math_index',
      'agentic_index',
    ])
    expect(radar?.axes[0]).toMatchObject({
      modelValue: 70,
      comparisonMedian: 80,
    })
    expect(radar?.axes[1]).toMatchObject({
      modelValue: 64,
      comparisonMedian: 75,
    })
    expect(radar?.axes[2].comparisonMedian).toBeUndefined()
    expect(radar?.hasComparison).toBe(true)

    const sparse = buildArtificialAnalysisReport({
      evaluations: {
        artificial_analysis_intelligence_index: 70,
        artificial_analysis_coding_index: 64,
      },
    })
    expect(buildArtificialAnalysisRadar(sparse, comparisons)).toBeNull()
  })

  it('maps creators to bundled icons and sanitizes unknown creator strings', () => {
    expect(getArtificialAnalysisCreatorIcon('OpenAI', 'GPT-5')).toBe('OpenAI')
    expect(getArtificialAnalysisCreatorIcon('Anthropic', 'Claude')).toBe(
      'Anthropic'
    )
    expect(getArtificialAnalysisCreatorIcon('Google DeepMind')).toBe('Google')
    expect(getArtificialAnalysisCreatorIcon('Z.ai')).toBe('ZAI')
    expect(getArtificialAnalysisCreatorIcon('Reka AI')).toBe('R')
    expect(
      getArtificialAnalysisCreatorIcon('https://evil.example/<img>', 'x')
    ).toBe('H')
  })
})
