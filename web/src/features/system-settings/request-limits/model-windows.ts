import { z } from 'zod'

export const fields = [
  'seconds',
  'requests',
  'input',
  'output',
  'total',
] as const
const ruleSchema = z.object({
  group: z.string(),
  models: z
    .array(z.string())
    .nullish()
    .transform((v) => v ?? []),
  regex: z.string().default(''),
  seconds: z.number(),
  requests: z.number().default(0),
  input: z.number().default(0),
  output: z.number().default(0),
  total: z.number().default(0),
})
export type Rule = z.infer<typeof ruleSchema>

export function parseWindows(raw: string): Rule[] | null {
  try {
    return z.array(ruleSchema).parse(JSON.parse(raw))
  } catch {
    return null
  }
}

export function validWindows(raw: string): boolean {
  const rules = parseWindows(raw)
  return (
    rules !== null &&
    rules.length <= 128 &&
    rules.every(
      (r) =>
        r.group.trim().length > 0 &&
        r.group === r.group.trim() &&
        r.group.length <= 128 &&
        (r.models.length > 0 || r.regex.trim().length > 0) &&
        r.regex.length <= 512 &&
        r.models.length <= 256 &&
        fields.every(
          (k) => Number.isInteger(r[k]) && r[k] >= 0 && r[k] <= 2147483647
        ) &&
        r.seconds > 0 &&
        r.seconds <= 31536000 &&
        Math.max(r.requests, r.input, r.output, r.total) > 0
    )
  )
}
