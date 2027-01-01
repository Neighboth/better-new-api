import { api } from '@/lib/api'

export const PERCENTILES = ['50', '75', '90', '95', '99'] as const
export type Percentile = (typeof PERCENTILES)[number]
export type PercentileValues = Record<Percentile, number | null>
export type TelemetryStats = {
  requests: number
  failed: number
  usage_requests: number
  prompt_tokens: number
  reasoning_tokens: number
  completion_tokens: number
  cache_read_tokens: number
  cache_observed: boolean
  availability: number | null
  percentiles: {
    ttft_ms: PercentileValues
    latency_ms: PercentileValues
    end_to_end_ms: PercentileValues
    throughput_tps: PercentileValues
  }
}
export type TelemetryPoint = TelemetryStats & { ts: number }
export type ModelTelemetry = {
  model: string
  total: TelemetryStats
  series: TelemetryPoint[]
  providers: (TelemetryStats & {
    channel_id: number
    group: string
    series?: TelemetryPoint[]
  })[]
  provider_totals?: ModelTelemetry['providers']
  incomplete: boolean
  percentile_method: string
  collection_scope: string
}

export async function getModelTelemetry(
  model: string,
  group?: string
): Promise<ModelTelemetry> {
  const response = await api.get<{ success: boolean; data: ModelTelemetry }>(
    '/api/model/telemetry',
    {
      params: { model, group: group || 'all', hours: 24 },
    }
  )
  if (!response.data.success) throw new Error('Model telemetry is unavailable')
  return response.data.data
}

export function percentileValue(
  stats: TelemetryStats | undefined,
  metric: keyof TelemetryStats['percentiles'],
  percentile: Percentile
): number {
  const value = stats?.percentiles[metric]?.[percentile]
  return typeof value === 'number' && Number.isFinite(value)
    ? value
    : Number.NaN
}

/** Empty hours break the line; they are not fabricated zero-value observations. */
export function hourlyTelemetrySeries(
  points: TelemetryPoint[],
  now = Date.now()
): (TelemetryPoint | { ts: number })[] {
  const end = Math.floor(now / 3600000) * 3600
  const byTime = new Map(points.map((point) => [point.ts, point]))
  return Array.from({ length: 24 }, (_, i) => {
    const ts = end - (23 - i) * 3600
    return byTime.get(ts) ?? { ts }
  })
}
