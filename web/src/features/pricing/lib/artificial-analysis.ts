/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
export type MetricValue = number | string | boolean

export type MetricKind =
  | 'score'
  | 'price'
  | 'speed'
  | 'latency'
  | 'tokens'
  | 'text'

export type MetricCategoryId =
  | 'indices'
  | 'knowledge'
  | 'coding'
  | 'math'
  | 'agentic'
  | 'multimodal'
  | 'speed'
  | 'price'
  | 'context'
  | 'other'

export interface MetricDefinition {
  id: string
  labelKey: string
  category: MetricCategoryId
  kind: MetricKind
  aliases: string[]
  highlight?: 'index' | 'efficiency'
  lowerIsBetter?: boolean
}

export interface MetricRow {
  key: string
  labelKey: string
  value: MetricValue
  category: MetricCategoryId
  kind: MetricKind
  normalizedKey: string
  definitionId?: string
}

export interface MetricSection {
  key: string
  titleKey: string
  rows: MetricRow[]
}

export interface MetricHighlight {
  key: string
  labelKey: string
  value: number
  formatted: string
  kind: MetricKind
  group: 'index' | 'efficiency'
}

export interface ArtificialAnalysisCategory {
  id: MetricCategoryId
  titleKey: string
  rows: MetricRow[]
}

export interface ArtificialAnalysisReport {
  sections: MetricSection[]
  categories: ArtificialAnalysisCategory[]
  highlights: MetricHighlight[]
  scoreHighlights: MetricHighlight[]
  efficiencyHighlights: MetricHighlight[]
  hasData: boolean
}

export interface ArtificialAnalysisComparisonModel {
  external_id: string
  slug?: string
  name: string
  creator?: string
  metrics?: Record<string, number | undefined>
}

export interface ArtificialAnalysisComparisonRow {
  id: string
  slug: string
  name: string
  creator: string
  value: number
  isCurrent: boolean
  iconName: string
}

export interface ArtificialAnalysisComparisonOption {
  id: string
  labelKey: string
  kind: MetricKind
  lowerIsBetter: boolean
  rows: ArtificialAnalysisComparisonRow[]
  currentValue: number
  bestValue: number
}

export interface ArtificialAnalysisRadarAxis {
  id: string
  labelKey: string
  modelValue: number
  comparisonMedian?: number
}

export interface ArtificialAnalysisRadar {
  axes: ArtificialAnalysisRadarAxis[]
  hasComparison: boolean
}

export const METRIC_CATEGORY_LABEL_KEYS: Record<MetricCategoryId, string> = {
  indices: 'Index scores',
  knowledge: 'Knowledge & reasoning',
  coding: 'Coding',
  math: 'Mathematics',
  agentic: 'Agentic & tools',
  multimodal: 'Multimodal',
  speed: 'Speed & latency',
  price: 'Pricing',
  context: 'Context & capabilities',
  other: 'Other metrics',
}

export const METRIC_CATEGORY_ORDER: MetricCategoryId[] = [
  'indices',
  'knowledge',
  'coding',
  'math',
  'agentic',
  'multimodal',
  'speed',
  'price',
  'context',
  'other',
]

const METRIC_DEFINITIONS: MetricDefinition[] = [
  {
    id: 'intelligence_index',
    labelKey: 'Intelligence Index',
    category: 'indices',
    kind: 'score',
    highlight: 'index',
    aliases: ['artificial_analysis_intelligence_index', 'intelligence_index'],
  },
  {
    id: 'coding_index',
    labelKey: 'Coding Index',
    category: 'indices',
    kind: 'score',
    highlight: 'index',
    aliases: ['artificial_analysis_coding_index', 'coding_index'],
  },
  {
    id: 'math_index',
    labelKey: 'Math Index',
    category: 'indices',
    kind: 'score',
    highlight: 'index',
    aliases: ['artificial_analysis_math_index', 'math_index'],
  },
  {
    id: 'agentic_index',
    labelKey: 'Agentic Index',
    category: 'indices',
    kind: 'score',
    highlight: 'index',
    aliases: ['artificial_analysis_agentic_index', 'agentic_index'],
  },
  {
    id: 'intelligence_index_cost',
    labelKey: 'Cost to run Intelligence Index',
    category: 'price',
    kind: 'price',
    highlight: 'efficiency',
    aliases: [
      'artificial_analysis_intelligence_index_cost',
      'intelligence_index_cost',
    ],
  },
  {
    id: 'mmlu_pro',
    labelKey: 'MMLU-Pro',
    category: 'knowledge',
    kind: 'score',
    aliases: ['mmlu_pro', 'mmlu'],
  },
  {
    id: 'gpqa_diamond',
    labelKey: 'GPQA Diamond',
    category: 'knowledge',
    kind: 'score',
    aliases: ['gpqa', 'gpqa_diamond'],
  },
  {
    id: 'humanitys_last_exam',
    labelKey: "Humanity's Last Exam",
    category: 'knowledge',
    kind: 'score',
    aliases: ['hle', 'humanitys_last_exam'],
  },
  {
    id: 'ifbench',
    labelKey: 'IFBench',
    category: 'knowledge',
    kind: 'score',
    aliases: ['ifbench'],
  },
  {
    id: 'aa_long_context_reasoning',
    labelKey: 'AA Long Context Reasoning',
    category: 'knowledge',
    kind: 'score',
    aliases: ['aa_lcr'],
  },
  {
    id: 'aa_omniscience',
    labelKey: 'AA-Omniscience',
    category: 'knowledge',
    kind: 'score',
    aliases: [
      'omniscience',
      'aa_omniscience',
      'aa_omniscience_index',
      'artificial_analysis_omniscience_index',
    ],
  },
  {
    id: 'livecodebench',
    labelKey: 'LiveCodeBench',
    category: 'coding',
    kind: 'score',
    aliases: ['livecodebench'],
  },
  {
    id: 'scicode',
    labelKey: 'SciCode',
    category: 'coding',
    kind: 'score',
    aliases: ['scicode'],
  },
  {
    id: 'terminal_bench_hard',
    labelKey: 'Terminal-Bench Hard',
    category: 'coding',
    kind: 'score',
    aliases: ['terminalbench_hard', 'terminal_bench_hard'],
  },
  {
    id: 'aime_2025',
    labelKey: 'AIME 2025',
    category: 'math',
    kind: 'score',
    aliases: ['aime', 'aime_25', 'aime_2025'],
  },
  {
    id: 'math_500',
    labelKey: 'MATH-500',
    category: 'math',
    kind: 'score',
    aliases: ['math_500', 'math500'],
  },
  {
    id: 'tau2_bench',
    labelKey: 'τ²-Bench',
    category: 'agentic',
    kind: 'score',
    aliases: [
      'tau2',
      'tau2_bench',
      'tau2_bench_telecom',
      'tau2_telecom',
      'τ²_bench',
    ],
  },
  {
    id: 'mmmu_pro',
    labelKey: 'MMMU-Pro',
    category: 'multimodal',
    kind: 'score',
    aliases: ['mmmu_pro', 'mmmu'],
  },
  {
    id: 'mathvista',
    labelKey: 'MathVista',
    category: 'multimodal',
    kind: 'score',
    aliases: ['mathvista'],
  },
  {
    id: 'docvqa',
    labelKey: 'DocVQA',
    category: 'multimodal',
    kind: 'score',
    aliases: ['docvqa'],
  },
  {
    id: 'chartqa',
    labelKey: 'ChartQA',
    category: 'multimodal',
    kind: 'score',
    aliases: ['chartqa'],
  },
  {
    id: 'video_mme',
    labelKey: 'Video-MME',
    category: 'multimodal',
    kind: 'score',
    aliases: ['video_mme', 'videomme'],
  },
  {
    id: 'output_speed_mean',
    labelKey: 'Mean output speed',
    category: 'speed',
    kind: 'speed',
    highlight: 'efficiency',
    aliases: [
      'mean_output_tokens_per_second',
      'mean_output_tokens_per_second_1m',
    ],
  },
  {
    id: 'output_speed_median',
    labelKey: 'Median output speed',
    category: 'speed',
    kind: 'speed',
    highlight: 'efficiency',
    aliases: ['median_output_tokens_per_second'],
  },
  {
    id: 'output_speed',
    labelKey: 'Output speed',
    category: 'speed',
    kind: 'speed',
    highlight: 'efficiency',
    aliases: ['output_tokens_per_second', 'tokens_per_second'],
  },
  {
    id: 'time_to_first_token',
    labelKey: 'Time to first token',
    category: 'speed',
    kind: 'latency',
    highlight: 'efficiency',
    aliases: [
      'time_to_first_token_seconds',
      'median_time_to_first_token_seconds',
      'time_to_first_token',
      'ttft_seconds',
    ],
  },
  {
    id: 'time_to_first_answer_token',
    labelKey: 'Time to first answer token',
    category: 'speed',
    kind: 'latency',
    aliases: [
      'time_to_first_answer_token_seconds',
      'median_time_to_first_answer_token_seconds',
      'time_to_first_answer_token',
    ],
  },
  {
    id: 'time_per_task',
    labelKey: 'Time per task',
    category: 'speed',
    kind: 'latency',
    highlight: 'efficiency',
    aliases: ['time_per_task_seconds', 'median_time_per_task_seconds'],
  },
  {
    id: 'end_to_end_time',
    labelKey: 'End-to-end response time',
    category: 'speed',
    kind: 'latency',
    aliases: [
      'end_to_end_time_seconds',
      'median_end_to_end_time_seconds',
      'end_to_end_time',
    ],
  },
  {
    id: 'input_price',
    labelKey: 'Input price (per 1M tokens)',
    category: 'price',
    kind: 'price',
    highlight: 'efficiency',
    aliases: [
      'price_1m_input_tokens',
      'input_price_1m_tokens',
      'input_price_per_1m_tokens',
    ],
  },
  {
    id: 'output_price',
    labelKey: 'Output price (per 1M tokens)',
    category: 'price',
    kind: 'price',
    highlight: 'efficiency',
    aliases: [
      'price_1m_output_tokens',
      'output_price_1m_tokens',
      'output_price_per_1m_tokens',
    ],
  },
  {
    id: 'blended_price',
    labelKey: 'Blended price (3:1)',
    category: 'price',
    kind: 'price',
    highlight: 'efficiency',
    aliases: ['price_1m_blended_3_to_1', 'blended_price_3_to_1'],
  },
  {
    id: 'cache_hit_price',
    labelKey: 'Cache hit price (per 1M tokens)',
    category: 'price',
    kind: 'price',
    aliases: [
      'price_1m_cache_hit_tokens',
      'price_1m_cache_read_tokens',
      'price_1m_cached_input_tokens',
      'price_1m_input_tokens_cache_hit',
    ],
  },
  {
    id: 'cache_write_price',
    labelKey: 'Cache write price (per 1M tokens)',
    category: 'price',
    kind: 'price',
    aliases: [
      'price_1m_cache_write_tokens',
      'price_1m_input_tokens_cache_write',
    ],
  },
  {
    id: 'context_window',
    labelKey: 'Context window',
    category: 'context',
    kind: 'tokens',
    highlight: 'efficiency',
    aliases: [
      'context_window_tokens',
      'context_window',
      'context_length',
      'context_length_tokens',
    ],
  },
  {
    id: 'max_output_tokens',
    labelKey: 'Maximum output tokens',
    category: 'context',
    kind: 'tokens',
    aliases: ['max_output_tokens', 'max_tokens'],
  },
  {
    id: 'knowledge_cutoff',
    labelKey: 'Knowledge cutoff',
    category: 'context',
    kind: 'text',
    aliases: ['knowledge_cutoff', 'knowledge_cutoff_date'],
  },
  {
    id: 'release_date',
    labelKey: 'Release date',
    category: 'context',
    kind: 'text',
    aliases: ['release_date', 'released_at'],
  },
]

const DEFINITION_BY_ALIAS = new Map<string, MetricDefinition>()
const DEFINITION_BY_ID = new Map<string, MetricDefinition>()
for (const definition of METRIC_DEFINITIONS) {
  DEFINITION_BY_ID.set(definition.id, definition)
  for (const alias of definition.aliases) {
    DEFINITION_BY_ALIAS.set(normalizeMetricKey(alias), definition)
  }
}

const METADATA_KEYS = new Set([
  'id',
  'slug',
  'name',
  'description',
  'url',
  'model_creator',
  'creator',
  'release_date',
  'tier',
])

const SECTION_TITLE_KEYS: Record<string, string> = {
  evaluations: 'Evaluations',
  pricing: 'Pricing',
  median: 'Median',
  mean: 'Mean',
  performance: 'Performance',
  performance_v3: 'Performance',
  speed: 'Speed & latency',
  context: 'Context & capabilities',
}

const NAMED_VALUE_KEYS = [
  'value',
  'score',
  'median',
  'mean',
  'result',
  'price',
  'tokens_per_second',
  'output_tokens_per_second',
]
const NAMED_LABEL_KEYS = [
  'name',
  'metric',
  'key',
  'label',
  'id',
  'benchmark',
  'dimension',
  'title',
]

const INDEX_HIGHLIGHT_DEFINITION_IDS = [
  'intelligence_index',
  'coding_index',
  'math_index',
  'agentic_index',
]

const EFFICIENCY_HIGHLIGHT_DEFINITION_GROUPS = [
  ['output_speed_mean', 'output_speed_median', 'output_speed'],
  ['time_to_first_token'],
  ['time_per_task'],
  ['input_price'],
  ['output_price'],
  ['blended_price'],
  ['context_window'],
  ['intelligence_index_cost'],
]

const COMPARISON_METRICS: Array<{
  id: string
  labelKey: string
  kind: MetricKind
  definitionIds: string[]
  lowerIsBetter?: boolean
}> = [
  {
    id: 'intelligence_index',
    labelKey: 'Intelligence Index',
    kind: 'score',
    definitionIds: ['intelligence_index'],
  },
  {
    id: 'coding_index',
    labelKey: 'Coding Index',
    kind: 'score',
    definitionIds: ['coding_index'],
  },
  {
    id: 'math_index',
    labelKey: 'Math Index',
    kind: 'score',
    definitionIds: ['math_index'],
  },
  {
    id: 'agentic_index',
    labelKey: 'Agentic Index',
    kind: 'score',
    definitionIds: ['agentic_index'],
  },
  {
    id: 'output_speed',
    labelKey: 'Output speed',
    kind: 'speed',
    definitionIds: ['output_speed_mean', 'output_speed_median', 'output_speed'],
  },
  {
    id: 'time_to_first_token',
    labelKey: 'Time to first token',
    kind: 'latency',
    definitionIds: ['time_to_first_token'],
    lowerIsBetter: true,
  },
  {
    id: 'input_price',
    labelKey: 'Input price (per 1M tokens)',
    kind: 'price',
    definitionIds: ['input_price'],
    lowerIsBetter: true,
  },
  {
    id: 'output_price',
    labelKey: 'Output price (per 1M tokens)',
    kind: 'price',
    definitionIds: ['output_price'],
    lowerIsBetter: true,
  },
]

const RADAR_METRICS = [
  { id: 'intelligence_index', labelKey: 'Intelligence Index' },
  { id: 'coding_index', labelKey: 'Coding Index' },
  { id: 'math_index', labelKey: 'Math Index' },
  { id: 'agentic_index', labelKey: 'Agentic Index' },
]

const CREATOR_ICON_RULES: Array<[RegExp, string]> = [
  [/openai|open ai|chatgpt|(^|\b)gpt/, 'OpenAI'],
  [/anthropic|claude/, 'Anthropic'],
  [/deepseek/, 'DeepSeek'],
  [/xai|x\.ai|grok/, 'XAI'],
  [/google|gemini|deepmind|alphabet/, 'Google'],
  [/gemma/, 'Gemma'],
  [/meta|llama/, 'Meta'],
  [/mistral/, 'Mistral'],
  [/alibaba|qwen/, 'Qwen'],
  [/moonshot|kimi/, 'Kimi'],
  [/zhipu|z\.ai|zai|chatglm|(^|\b)glm/, 'ZAI'],
  [/minimax/, 'Minimax'],
  [/cohere/, 'Cohere'],
  [/amazon|aws|bedrock/, 'Bedrock'],
  [/microsoft|(^|\b)phi/, 'Microsoft'],
  [/nvidia/, 'Nvidia'],
  [/baidu|ernie/, 'Baidu'],
  [/bytedance|doubao/, 'Doubao'],
  [/tencent|hunyuan/, 'Hunyuan'],
  [/ai21/, 'Ai21'],
  [/ai2|allen/, 'Ai2'],
  [/perplexity/, 'Perplexity'],
  [/upstage/, 'Upstage'],
  [/01[.-]?ai|(^|\b)yi\b/, 'Yi'],
]

export function normalizeMetricKey(value: string): string {
  return value
    .toLowerCase()
    .replaceAll(/[^\p{L}\p{N}]+/gu, '_')
    .replaceAll(/^_+|_+$/g, '')
}

function metricLeaf(key: string): string {
  const index = key.lastIndexOf('.')
  return index >= 0 && index + 1 < key.length ? key.slice(index + 1) : key
}

function resolveMetricDefinition(
  key: string,
  explicitLabel?: string
): MetricDefinition | undefined {
  if (explicitLabel) {
    const byLabel = DEFINITION_BY_ALIAS.get(normalizeMetricKey(explicitLabel))
    if (byLabel) return byLabel
  }
  return DEFINITION_BY_ALIAS.get(normalizeMetricKey(metricLeaf(key)))
}

export function humanizeMetricKey(key: string): string {
  const leaf = metricLeaf(key)
  const cleaned = leaf
    .replaceAll(/artificial_analysis[_\s]*/gi, '')
    .replaceAll(/_1m_/gi, ' per 1M ')
    .replaceAll(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replaceAll(/[_\-.]+/g, ' ')
    .replaceAll(/\s+/g, ' ')
    .trim()
  if (!cleaned) return leaf || key
  return cleaned.charAt(0).toUpperCase() + cleaned.slice(1)
}

export function inferMetricKind(key: string): MetricKind {
  const normalized = normalizeMetricKey(key)
  if (normalized.includes('price') || normalized.includes('cost')) {
    return 'price'
  }
  if (
    normalized.includes('token') &&
    (normalized.includes('second') || normalized.includes('per_second'))
  ) {
    return 'speed'
  }
  if (
    normalized.includes('second') ||
    normalized.startsWith('time_to_') ||
    normalized.startsWith('time_per_') ||
    normalized.includes('latency')
  ) {
    return 'latency'
  }
  if (normalized.includes('context') || normalized.includes('token')) {
    return 'tokens'
  }
  return 'score'
}

export interface FormatMetricOptions {
  t?: (key: string) => string
  locale?: string
  kind?: MetricKind
}

export function formatMetricValue(
  value: MetricValue,
  key = '',
  options: FormatMetricOptions = {}
): string {
  const translate = options.t ?? ((source: string) => source)
  if (typeof value === 'boolean') return translate(value ? 'Yes' : 'No')
  if (typeof value === 'string') return value
  if (!Number.isFinite(value)) return '—'
  const locale = options.locale ?? 'en-US'
  const kind = options.kind ?? inferMetricKind(key)
  if (kind === 'price') {
    return `$${value.toLocaleString(locale, {
      minimumFractionDigits: 2,
      maximumFractionDigits: 4,
    })}`
  }
  if (kind === 'speed') {
    return `${value.toLocaleString(locale, {
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
    })} tok/s`
  }
  if (kind === 'latency') {
    return `${value.toLocaleString(locale, {
      minimumFractionDigits: 1,
      maximumFractionDigits: 1,
    })} s`
  }
  if (kind === 'tokens') {
    return new Intl.NumberFormat(locale, {
      notation: 'compact',
      maximumFractionDigits: 1,
    }).format(value)
  }
  if (Number.isInteger(value)) return value.toLocaleString(locale)
  return value.toLocaleString(locale, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })
}

function createMetricRow(
  key: string,
  value: MetricValue,
  explicitLabel?: string
): MetricRow {
  const definition = resolveMetricDefinition(key, explicitLabel)
  const leaf = explicitLabel ?? metricLeaf(key)
  if (definition) {
    return {
      key,
      labelKey: definition.labelKey,
      value,
      category: definition.category,
      kind: definition.kind,
      normalizedKey: normalizeMetricKey(leaf),
      definitionId: definition.id,
    }
  }
  return {
    key,
    labelKey: explicitLabel ?? humanizeMetricKey(leaf),
    value,
    category: 'other',
    kind: typeof value === 'string' ? 'text' : inferMetricKind(key),
    normalizedKey: normalizeMetricKey(leaf),
  }
}

function pushRow(
  rows: MetricRow[],
  key: string,
  value: unknown,
  limit: number,
  explicitLabel?: string
): void {
  if (rows.length >= limit || value == null) return
  if (typeof value === 'number' && Number.isFinite(value)) {
    rows.push(createMetricRow(key, value, explicitLabel))
    return
  }
  if (typeof value === 'string' && value.length <= 160) {
    rows.push(createMetricRow(key, value, explicitLabel))
    return
  }
  if (typeof value === 'boolean') {
    rows.push(createMetricRow(key, value, explicitLabel))
  }
}

function flattenMetrics(
  value: unknown,
  prefix: string,
  depth: number,
  rows: MetricRow[],
  limit = 240
): void {
  if (rows.length >= limit || depth > 5 || value == null) return
  if (typeof value !== 'object') {
    pushRow(rows, prefix, value, limit)
    return
  }
  if (Array.isArray(value)) {
    for (const [index, item] of value.entries()) {
      if (rows.length >= limit) return
      if (typeof item !== 'object' || item == null) {
        pushRow(rows, `${prefix} ${index + 1}`, item, limit)
        continue
      }
      // AA payloads contain arrays of benchmark objects such as
      // {name: "GPQA", score: 82.4}; turn them into named metric rows.
      const record = item as Record<string, unknown>
      const label = NAMED_LABEL_KEYS.map((k) => record[k]).find(
        (entry): entry is string =>
          typeof entry === 'string' && entry.trim() !== ''
      )
      const numericKey = NAMED_VALUE_KEYS.find(
        (k) => typeof record[k] === 'number' && Number.isFinite(record[k])
      )
      if (label && numericKey) {
        const normalizedLabel = label.trim().replaceAll(/\s+/g, ' ')
        const rowKey = `${prefix}.${normalizedLabel}`
        pushRow(rows, rowKey, record[numericKey], limit, normalizedLabel)
        continue
      }
      flattenMetrics(item, `${prefix} ${index + 1}`, depth + 1, rows, limit)
    }
    return
  }
  for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
    if (rows.length >= limit || METADATA_KEYS.has(key.toLowerCase())) continue
    const next = prefix ? `${prefix}.${key}` : key
    flattenMetrics(child, next, depth + 1, rows, limit)
  }
}

/**
 * Splits an Artificial Analysis payload into flat chart/table sections. Numbers
 * are rendered as horizontal bars and every string/number becomes a table row.
 */
export function buildArtificialAnalysisSections(
  payload: unknown
): MetricSection[] {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) {
    return []
  }
  const sections: MetricSection[] = []
  for (const [key, value] of Object.entries(
    payload as Record<string, unknown>
  )) {
    if (METADATA_KEYS.has(key.toLowerCase())) continue
    const rows: MetricRow[] = []
    flattenMetrics(value, key, 0, rows)
    if (rows.length > 0) {
      sections.push({
        key,
        titleKey:
          SECTION_TITLE_KEYS[key.toLowerCase()] ?? humanizeMetricKey(key),
        rows,
      })
    }
  }
  return sections
}

function extractHighlights(rows: MetricRow[]): MetricHighlight[] {
  const firstNumericByDefinition = new Map<string, MetricRow>()
  for (const row of rows) {
    if (!row.definitionId || typeof row.value !== 'number') continue
    if (!firstNumericByDefinition.has(row.definitionId)) {
      firstNumericByDefinition.set(row.definitionId, row)
    }
  }
  const highlights: MetricHighlight[] = []
  for (const definitionId of INDEX_HIGHLIGHT_DEFINITION_IDS) {
    const row = firstNumericByDefinition.get(definitionId)
    if (!row || typeof row.value !== 'number') continue
    highlights.push({
      key: row.key,
      labelKey: row.labelKey,
      value: row.value,
      formatted: formatMetricValue(row.value, row.key, { kind: row.kind }),
      kind: row.kind,
      group: 'index',
    })
  }
  for (const definitionIds of EFFICIENCY_HIGHLIGHT_DEFINITION_GROUPS) {
    let row: MetricRow | undefined
    for (const definitionId of definitionIds) {
      row = firstNumericByDefinition.get(definitionId)
      if (row) break
    }
    if (!row || typeof row.value !== 'number') continue
    highlights.push({
      key: row.key,
      labelKey: row.labelKey,
      value: row.value,
      formatted: formatMetricValue(row.value, row.key, { kind: row.kind }),
      kind: row.kind,
      group: 'efficiency',
    })
  }
  return highlights
}

/**
 * Builds the full model detail report: localized label keys, category tables,
 * KPI highlights and the generic flattened sections.
 */
export function buildArtificialAnalysisReport(
  payload: unknown
): ArtificialAnalysisReport {
  const sections = buildArtificialAnalysisSections(payload)
  const allRows = sections.flatMap((section) => section.rows)
  if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
    const record = payload as Record<string, unknown>
    for (const key of ['release_date', 'knowledge_cutoff']) {
      const value = record[key]
      if (typeof value !== 'string' && typeof value !== 'number') continue
      const row = createMetricRow(key, value)
      if (!allRows.some((entry) => entry.normalizedKey === row.normalizedKey)) {
        allRows.push(row)
      }
    }
  }
  const grouped = new Map<MetricCategoryId, MetricRow[]>()
  const seen = new Set<string>()
  for (const row of allRows) {
    const dedupeKey =
      row.category === 'other' ? `other:${row.key}` : row.normalizedKey
    if (seen.has(dedupeKey)) continue
    seen.add(dedupeKey)
    const list = grouped.get(row.category) ?? []
    list.push(row)
    grouped.set(row.category, list)
  }
  const categories: ArtificialAnalysisCategory[] = []
  for (const id of METRIC_CATEGORY_ORDER) {
    const rows = grouped.get(id)
    if (!rows || rows.length === 0) continue
    categories.push({
      id,
      titleKey: METRIC_CATEGORY_LABEL_KEYS[id],
      rows,
    })
  }
  const highlights = extractHighlights(allRows)
  return {
    sections,
    categories,
    highlights,
    scoreHighlights: highlights.filter((item) => item.group === 'index'),
    efficiencyHighlights: highlights.filter(
      (item) => item.group === 'efficiency'
    ),
    hasData: allRows.length > 0,
  }
}

/** Headline benchmark tiles shown above the per-section charts. */
export function buildArtificialAnalysisHighlights(
  payload: unknown
): MetricHighlight[] {
  return buildArtificialAnalysisReport(payload).highlights
}

function findRowValue(
  rows: MetricRow[],
  definitionIds: string[]
): number | undefined {
  for (const definitionId of definitionIds) {
    const row = rows.find((entry) => entry.definitionId === definitionId)
    if (row && typeof row.value === 'number') return row.value
  }
  return undefined
}

function metricValueForDefinitions(
  metrics: Record<string, number | undefined> | undefined,
  definitionIds: string[]
): number | undefined {
  if (!metrics) return undefined
  const wanted = new Set(definitionIds)
  for (const [key, value] of Object.entries(metrics)) {
    if (typeof value !== 'number' || !Number.isFinite(value)) continue
    const definition = resolveMetricDefinition(key)
    if (definition && wanted.has(definition.id)) return value
  }
  return undefined
}

function median(values: number[]): number | undefined {
  if (values.length === 0) return undefined
  const sorted = [...values].sort((a, b) => a - b)
  const middle = Math.floor(sorted.length / 2)
  if (sorted.length % 2 === 1) return sorted[middle]
  return (sorted[middle - 1] + sorted[middle]) / 2
}

/**
 * Builds the comparison charts against other cached Artificial Analysis models.
 * Options are only returned when the current model and at least one comparison
 * model share a value for that metric.
 */
export function buildArtificialAnalysisComparisonOptions(
  report: ArtificialAnalysisReport,
  model: { name: string; creator?: string; slug?: string },
  comparisons: ArtificialAnalysisComparisonModel[] = []
): ArtificialAnalysisComparisonOption[] {
  const currentRows = report.categories.flatMap((category) => category.rows)
  const options: ArtificialAnalysisComparisonOption[] = []
  for (const definition of COMPARISON_METRICS) {
    const currentValue = findRowValue(currentRows, definition.definitionIds)
    if (currentValue === undefined) continue
    const rows: ArtificialAnalysisComparisonRow[] = [
      {
        id: 'current',
        slug: model.slug ?? '',
        name: model.name || '—',
        creator: model.creator ?? '',
        value: currentValue,
        isCurrent: true,
        iconName: getArtificialAnalysisCreatorIcon(model.creator, model.name),
      },
    ]
    const seenIds = new Set<string>()
    const currentSlug = (model.slug ?? '').toLowerCase()
    for (const comparison of comparisons) {
      const value = metricValueForDefinitions(
        comparison.metrics,
        definition.definitionIds
      )
      if (value === undefined) continue
      const id =
        comparison.external_id ||
        comparison.slug ||
        `${comparison.name}:${comparison.creator ?? ''}`
      const comparisonSlug = (comparison.slug ?? '').toLowerCase()
      if (
        currentSlug &&
        (id.toLowerCase() === currentSlug || comparisonSlug === currentSlug)
      ) {
        continue
      }
      if (seenIds.has(id)) continue
      seenIds.add(id)
      rows.push({
        id,
        slug: comparison.slug || comparison.external_id,
        name: comparison.name || comparison.slug || comparison.external_id,
        creator: comparison.creator ?? '',
        value,
        isCurrent: false,
        iconName: getArtificialAnalysisCreatorIcon(
          comparison.creator,
          comparison.name
        ),
      })
    }
    if (rows.length < 2) continue
    const lowerIsBetter = definition.lowerIsBetter ?? false
    rows.sort((a, b) => {
      if (a.value !== b.value) {
        return lowerIsBetter ? a.value - b.value : b.value - a.value
      }
      if (a.isCurrent !== b.isCurrent) return a.isCurrent ? -1 : 1
      return a.name.localeCompare(b.name)
    })
    options.push({
      id: definition.id,
      labelKey: definition.labelKey,
      kind: definition.kind,
      lowerIsBetter,
      rows,
      currentValue,
      bestValue: rows[0].value,
    })
  }
  return options
}

export function buildArtificialAnalysisRadar(
  report: ArtificialAnalysisReport,
  comparisons: ArtificialAnalysisComparisonModel[] = []
): ArtificialAnalysisRadar | null {
  const currentRows = report.categories.flatMap((category) => category.rows)
  const axes: ArtificialAnalysisRadarAxis[] = []
  for (const metric of RADAR_METRICS) {
    const modelValue = findRowValue(currentRows, [metric.id])
    if (modelValue === undefined) continue
    const comparisonValues: number[] = []
    for (const comparison of comparisons) {
      const value = metricValueForDefinitions(comparison.metrics, [metric.id])
      if (value !== undefined) comparisonValues.push(value)
    }
    const comparisonMedian = median(comparisonValues)
    axes.push({
      id: metric.id,
      labelKey: metric.labelKey,
      modelValue,
      ...(comparisonMedian === undefined ? {} : { comparisonMedian }),
    })
  }
  if (axes.length < 3) return null
  return {
    axes,
    hasComparison: axes.some((axis) => axis.comparisonMedian !== undefined),
  }
}

/**
 * Maps a creator name to a bundled @lobehub/icons key. Unknown creators fall
 * back to a single letter so upstream payload strings can never become image
 * URLs inside the icon renderer.
 */
export function getArtificialAnalysisCreatorIcon(
  creator?: string,
  fallback?: string
): string {
  const source = `${creator ?? ''} ${fallback ?? ''}`.trim().toLowerCase()
  for (const [pattern, icon] of CREATOR_ICON_RULES) {
    if (pattern.test(source)) return icon
  }
  const letter = source.match(/[a-z0-9]/i)
  if (letter) return letter[0].toUpperCase()
  const firstChar = [...`${creator ?? fallback ?? ''}`.trim()][0]
  return firstChar ? firstChar.toUpperCase() : '?'
}
