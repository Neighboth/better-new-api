export interface MetricSection {
  key: string
  rows: Array<{ key: string; label: string; value: number | string }>
}

export interface MetricHighlight {
  key: string
  label: string
  value: number | string
  formatted: string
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

export function humanizeMetricKey(key: string): string {
  const cleaned = key
    .replaceAll(/artificial_analysis[_\s]*/gi, '')
    .replaceAll(/_1m_/gi, ' per 1M ')
    .replaceAll(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replaceAll(/[_\-.]+/g, ' ')
    .replaceAll(/\s+/g, ' ')
    .trim()
  if (!cleaned) return key
  return cleaned.charAt(0).toUpperCase() + cleaned.slice(1)
}

export function formatMetricValue(
  value: number | string,
  key = ''
): string {
  if (typeof value !== 'number') return value
  const lower = key.toLowerCase()
  if (lower.includes('price') || lower.includes('cost')) {
    return `$${value.toLocaleString('en-US', {
      minimumFractionDigits: 2,
      maximumFractionDigits: 4,
    })}`
  }
  if (lower.includes('token') && lower.includes('second')) {
    return `${value.toFixed(1)} tok/s`
  }
  if (lower.includes('second') && !lower.includes('token')) {
    return `${value.toFixed(1)} s`
  }
  return Number.isInteger(value)
    ? value.toLocaleString('en-US')
    : value.toFixed(2)
}

function pushRow(
  rows: MetricSection['rows'],
  key: string,
  value: unknown,
  limit: number
): void {
  if (rows.length >= limit || value == null) return
  if (typeof value === 'number' && Number.isFinite(value)) {
    rows.push({ key, label: humanizeMetricKey(key), value })
    return
  }
  if (typeof value === 'string' && value.length <= 160) {
    rows.push({ key, label: humanizeMetricKey(key), value })
    return
  }
  if (typeof value === 'boolean') {
    rows.push({ key, label: humanizeMetricKey(key), value: value ? 'Yes' : 'No' })
  }
}

function flattenMetrics(
  value: unknown,
  prefix: string,
  depth: number,
  rows: MetricSection['rows'],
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
      // AA Pro payloads contain arrays of benchmark objects such as
      // {name: "GPQA", score: 82.4}; turn them into named metric rows.
      const record = item as Record<string, unknown>
      const label = NAMED_LABEL_KEYS.map((k) => record[k])
        .find((v): v is string => typeof v === 'string' && v.trim() !== '')
        ?.trim()
      const numericKey = NAMED_VALUE_KEYS.find(
        (k) => typeof record[k] === 'number' && Number.isFinite(record[k])
      )
      if (label && numericKey) {
        const rowKey = `${prefix}.${label.replaceAll(/\s+/g, ' ')}`
        pushRow(rows, rowKey, record[numericKey], limit)
        continue
      }
      flattenMetrics(item, `${prefix} ${index + 1}`, depth + 1, rows, limit)
    }
    return
  }
  for (const [key, child] of Object.entries(value as Record<string, unknown>)) {
    if (rows.length >= limit) return
    const next = prefix ? `${prefix}.${key}` : key
    flattenMetrics(child, next, depth + 1, rows, limit)
  }
}

/**
 * Splits an Artificial Analysis payload into chart/table sections. Numbers are
 * rendered as horizontal bars and every string/number becomes a table row.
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
    const rows: MetricSection['rows'] = []
    flattenMetrics(value, key, 0, rows)
    if (rows.length > 0) sections.push({ key, rows })
  }
  return sections
}

const HIGHLIGHT_ORDER = [
  'artificial_analysis_intelligence_index',
  'artificial_analysis_coding_index',
  'artificial_analysis_agentic_index',
  'mean_output_tokens_per_second',
  'median_output_tokens_per_second',
  'time_per_task_seconds',
  'price_1m_input_tokens',
  'price_1m_output_tokens',
  'artificial_analysis_intelligence_index_cost',
]

/** Headline benchmark tiles shown above the per-section charts. */
export function buildArtificialAnalysisHighlights(
  payload: unknown
): MetricHighlight[] {
  const rows = buildArtificialAnalysisSections(payload).flatMap((s) => s.rows)
  const bySuffix = new Map<string, MetricSection['rows'][number]>()
  for (const row of rows) {
    if (typeof row.value !== 'number') continue
    const leaf = row.key.split('.').pop() ?? row.key
    if (!bySuffix.has(leaf)) bySuffix.set(leaf, row)
  }
  const highlights: MetricHighlight[] = []
  for (const key of HIGHLIGHT_ORDER) {
    const row = bySuffix.get(key)
    if (!row || typeof row.value !== 'number') continue
    highlights.push({
      key: row.key,
      label: humanizeMetricKey(key),
      value: row.value,
      formatted: formatMetricValue(row.value, key),
    })
  }
  return highlights
}
