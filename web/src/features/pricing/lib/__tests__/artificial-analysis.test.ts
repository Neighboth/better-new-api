import { describe, expect, it } from 'vitest'

import {
  buildArtificialAnalysisHighlights,
  buildArtificialAnalysisSections,
  formatMetricValue,
} from '../artificial-analysis'

describe('Artificial Analysis payload sections', () => {
  it('turns benchmark numbers and strings into chart/table rows and skips identifiers', () => {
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
        label: 'Evaluations intelligence index',
        value: 70.5,
      },
      { key: 'evaluations.mmlu_pro', label: 'Evaluations mmlu pro', value: 88 },
    ])
    expect(sections[1].rows).toContainEqual({
      key: 'pricing.tier',
      label: 'Pricing tier',
      value: 'standard',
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

    expect(sections[0].rows).toContainEqual({
      key: 'evaluations.GPQA Diamond',
      label: 'Evaluations GPQA Diamond',
      value: 84.2,
    })
    expect(sections[0].rows).toContainEqual({
      key: 'evaluations.LiveCodeBench',
      label: 'Evaluations Live Code Bench',
      value: 72.1,
    })
    expect(sections[1].rows).toContainEqual(
      expect.objectContaining({ value: 115.5 })
    )
  })

  it('builds headline highlights and formats units for price and speed', () => {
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

    expect(highlights.map((item) => item.label)).toEqual([
      'Intelligence index',
      'Coding index',
      'Mean output tokens per second',
      'Time per task seconds',
      'Price per 1 M input tokens',
      'Price per 1 M output tokens',
    ])
    expect(
      formatMetricValue(4, 'pricing.price_1m_input_tokens')
    ).toBe('$4.00')
    expect(
      formatMetricValue(115.5, 'performance_v3.mean_output_tokens_per_second')
    ).toBe('115.5 tok/s')
  })

  it('returns no sections for a missing or non-object payload', () => {
    expect(buildArtificialAnalysisSections(null)).toEqual([])
    expect(buildArtificialAnalysisSections('text')).toEqual([])
    expect(buildArtificialAnalysisSections([])).toEqual([])
  })
})
