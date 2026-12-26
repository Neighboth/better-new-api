export interface MetricSection {
  key: string
  rows: Array<{ key: string; label: string; value: number | string }>
}

export function humanizeMetricKey(key: string): string {
  const spaced = key
    .replaceAll(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replaceAll(/[_\-]+/g, ' ')
    .trim()
  if (!spaced) return key
  return spaced.charAt(0).toUpperCase() + spaced.slice(1)
}

export function formatMetricValue(value: number | string): string {
  if (typeof value !== 'number') return value
  return Number.isInteger(value) ? value.toLocaleString() : value.toFixed(2)
}

function flattenMetrics(
  value: unknown,
  prefix: string,
  depth: number,
  rows: MetricSection['rows'],
  limit = 80
): void {
  if (rows.length >= limit || depth > 3 || value == null) return
  if (typeof value === 'number' && Number.isFinite(value)) {
    rows.push({ key: prefix, label: humanizeMetricKey(prefix), value })
    return
  }
  if (typeof value === 'string') {
    if (value.length <= 160) {
      rows.push({ key: prefix, label: humanizeMetricKey(prefix), value })
    }
    return
  }
  if (typeof value === 'boolean') {
    rows.push({
      key: prefix,
      label: humanizeMetricKey(prefix),
      value: value ? 'Yes' : 'No',
    })
    return
  }
  if (Array.isArray(value)) {
    value.forEach((item, index) => {
      if (rows.length >= limit) return
      if (typeof item === 'number' || typeof item === 'string') {
        flattenMetrics(item, `${prefix} ${index + 1}`, depth + 1, rows, limit)
      }
    })
    return
  }
  if (typeof value === 'object') {
    for (const [key, child] of Object.entries(
      value as Record<string, unknown>
    )) {
      if (rows.length >= limit) return
      const next = prefix ? `${prefix}.${key}` : key
      flattenMetrics(child, next, depth + 1, rows, limit)
    }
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
    // Identifiers and URLs are metadata, not benchmark rows.
    if (
      [
        'id',
        'slug',
        'name',
        'description',
        'url',
        'model_creator',
        'creator',
      ].includes(key.toLowerCase())
    ) {
      continue
    }
    const rows: MetricSection['rows'] = []
    flattenMetrics(value, key, 0, rows)
    if (rows.length > 0) {
      sections.push({ key, rows })
    }
  }
  return sections
}
