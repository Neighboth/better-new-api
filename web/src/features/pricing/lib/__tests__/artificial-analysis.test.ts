import { describe, expect, it } from 'vitest'

import { buildArtificialAnalysisSections } from '../artificial-analysis'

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
        label: 'Evaluations.artificial analysis intelligence index',
        value: 70.5,
      },
      { key: 'evaluations.mmlu_pro', label: 'Evaluations.mmlu pro', value: 88 },
    ])
    expect(sections[1].rows).toContainEqual({
      key: 'pricing.tier',
      label: 'Pricing.tier',
      value: 'standard',
    })
  })

  it('returns no sections for a missing or non-object payload', () => {
    expect(buildArtificialAnalysisSections(null)).toEqual([])
    expect(buildArtificialAnalysisSections('text')).toEqual([])
    expect(buildArtificialAnalysisSections([])).toEqual([])
  })
})
