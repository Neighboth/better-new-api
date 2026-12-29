import { z } from 'zod'

import type { CombinedModelRow } from '../types'

export const COMBINED_MODEL_ERROR =
  'Use unique model IDs without spaces or commas, 1–16 distinct non-alias variants, and context limits from 0 to 2147483647. Up to 64 combined models are allowed; aliases cannot overlap model mapping.'

export const combinedModelRowsSchema = z.array(
  z.object({
    editor_id: z.string().optional(),
    alias: z.string(),
    show_variants: z.boolean().optional(),
    variants: z.array(
      z.object({
        editor_id: z.string().optional(),
        model: z.string(),
        max_context_tokens: z.number().optional(),
      })
    ),
  })
)

export function combinedModelsFromSetting(value: unknown): CombinedModelRow[] {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return []
  const rows = Object.entries(value).map(([alias, config]) => ({
    ...(typeof config === 'object' && config !== null ? config : {}),
    alias,
  }))
  const result = combinedModelRowsSchema.safeParse(rows)
  if (!result.success) return []
  return result.data.map((row) => ({
    ...row,
    editor_id: crypto.randomUUID(),
    variants: row.variants.map((variant) => ({
      ...variant,
      editor_id: crypto.randomUUID(),
    })),
  }))
}

export function validCombinedModels(
  rows: CombinedModelRow[],
  mappingJSON?: string
): boolean {
  if (rows.length > 64) return false
  const aliases = new Set(rows.map((row) => row.alias))
  if (aliases.size !== rows.length) return false
  const encoder = new TextEncoder()
  const validID = (id: string): boolean =>
    id.length > 0 &&
    encoder.encode(id).length <= 255 &&
    !/[\s,\p{Cc}]/u.test(id)
  for (const row of rows) {
    if (
      !validID(row.alias) ||
      !row.variants.length ||
      row.variants.length > 16
    ) {
      return false
    }
    const names = new Set<string>()
    for (const variant of row.variants) {
      const limit = variant.max_context_tokens ?? 0
      if (
        !validID(variant.model) ||
        names.has(variant.model) ||
        aliases.has(variant.model) ||
        !Number.isInteger(limit) ||
        limit < 0 ||
        limit > 2147483647
      ) {
        return false
      }
      names.add(variant.model)
    }
  }
  if (mappingJSON?.trim()) {
    try {
      const mapping: unknown = JSON.parse(mappingJSON)
      if (mapping && typeof mapping === 'object' && !Array.isArray(mapping)) {
        for (const [origin, target] of Object.entries(mapping)) {
          if (
            aliases.has(origin) ||
            (typeof target === 'string' && aliases.has(target))
          ) {
            return false
          }
        }
      }
    } catch {
      // The mapping field owns its JSON validation error.
    }
  }
  return true
}
