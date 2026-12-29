import { describe, expect, it } from 'vitest'

import { channelSchema, type CombinedModelRow } from '../../types'
import {
  buildSettingJSON,
  channelFormSchema,
  transformChannelToFormDefaults,
} from '../channel-form'
import {
  combinedModelsFromSetting,
  validCombinedModels,
} from '../combined-models'

const rows: CombinedModelRow[] = [
  {
    alias: 'deepseek-combined',
    show_variants: true,
    variants: [
      { model: 'flash', max_context_tokens: 64000 },
      { model: 'stable', max_context_tokens: 0 },
    ],
  },
]

const storedChannel = {
  id: 1,
  type: 1,
  name: 'Provider',
  key: 'fixture',
  models: 'deepseek-combined',
  group: 'default',
  status: 1,
  created_time: 0,
  test_time: 0,
  response_time: 0,
  balance_updated_time: 0,
}

describe('combined model form persistence', () => {
  it('round-trips ordered variants, explicit unlimited context and separate visibility through channel settings', () => {
    const channel = channelSchema.parse({
      ...storedChannel,
      setting: JSON.stringify({
        combined_models: {
          'deepseek-combined': {
            show_variants: true,
            variants: rows[0].variants,
          },
        },
      }),
    })
    const form = channelFormSchema.parse(
      transformChannelToFormDefaults(channel)
    )
    expect(form.combined_models).toMatchObject(rows)
    const setting = JSON.parse(buildSettingJSON(form))
    expect(setting.combined_models).toEqual({
      'deepseek-combined': { show_variants: true, variants: rows[0].variants },
    })
    expect(combinedModelsFromSetting(setting.combined_models)).toMatchObject(
      rows
    )
    expect(buildSettingJSON(form)).not.toContain('editor_id')
    expect(
      JSON.parse(buildSettingJSON({ ...form, combined_models: [] }))
    ).not.toHaveProperty('combined_models')
  })

  it('accepts maximum UTF-8 IDs and context limits but rejects invalid combined settings at the form field', () => {
    expect(
      validCombinedModels([
        {
          alias: '界'.repeat(85),
          variants: [
            { model: 'x'.repeat(255), max_context_tokens: 2147483647 },
          ],
        },
      ])
    ).toBe(true)
    const channel = channelSchema.parse(storedChannel)
    const result = channelFormSchema.safeParse({
      ...transformChannelToFormDefaults(channel),
      combined_models: [{ alias: 'alias', variants: [] }],
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(
        result.error.issues.some((issue) => issue.path[0] === 'combined_models')
      ).toBe(true)
    }
  })

  it.each([
    ['duplicate alias', [...rows, ...rows]],
    ['empty variants', [{ alias: 'alias', variants: [] }]],
    ['nested alias', [{ alias: 'alias', variants: [{ model: 'alias' }] }]],
    [
      'duplicate variant',
      [{ alias: 'alias', variants: [{ model: 'flash' }, { model: 'flash' }] }],
    ],
    [
      'too many aliases',
      Array.from({ length: 65 }, (_, i) => ({
        alias: `alias-${i}`,
        variants: [{ model: 'flash' }],
      })),
    ],
    [
      'too many variants',
      [
        {
          alias: 'alias',
          variants: Array.from({ length: 17 }, (_, i) => ({
            model: `variant-${i}`,
          })),
        },
      ],
    ],
    [
      'oversized UTF-8 alias',
      [{ alias: '界'.repeat(86), variants: [{ model: 'flash' }] }],
    ],
    ...['', 'model name', 'model,name', 'model\nname', 'model\u0085name'].map(
      (model) =>
        [
          'invalid variant ID',
          [{ alias: 'alias', variants: [{ model }] }],
        ] as const
    ),
    ...[-1, 1.5, 2147483648, Infinity, Number.NaN].map(
      (limit) =>
        [
          'invalid context limit',
          [
            {
              alias: 'alias',
              variants: [{ model: 'flash', max_context_tokens: limit }],
            },
          ],
        ] as const
    ),
  ] as Array<[string, CombinedModelRow[]]>)(
    'rejects %s before serialization',
    (_, value) => {
      expect(validCombinedModels(value)).toBe(false)
    }
  )

  it('rejects mapping origins or targets that collide with aliases while allowing variant mappings', () => {
    expect(validCombinedModels(rows, '{"deepseek-combined":"upstream"}')).toBe(
      false
    )
    expect(validCombinedModels(rows, '{"flash":"deepseek-combined"}')).toBe(
      false
    )
    expect(validCombinedModels(rows, '{"flash":"upstream"}')).toBe(true)
  })
})
