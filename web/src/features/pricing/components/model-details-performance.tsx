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
import { useTranslation } from 'react-i18next'

import {
  hourlyTelemetrySeries,
  percentileValue,
  type ModelTelemetry,
  type Percentile,
} from '../lib/model-telemetry'
import { ModelMetricChart } from './model-metric-chart'

export function ModelDetailsPerformance(props: {
  telemetry?: ModelTelemetry
  percentile: Percentile
}) {
  const { t } = useTranslation()
  const hours = hourlyTelemetrySeries(props.telemetry?.series ?? [])
  const metrics = [
    { key: 'throughput_tps', label: t('Throughput'), unit: ' t/s' },
    { key: 'ttft_ms', label: t('Time to first token'), unit: ' ms' },
    { key: 'latency_ms', label: t('Serving latency'), unit: ' ms' },
    { key: 'end_to_end_ms', label: t('End-to-end latency'), unit: ' ms' },
  ] as const
  return (
    <div className='space-y-3'>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Local measurements from successful responses in the last 24 hours. Throughput requires streaming generation timing. Missing measurements remain unavailable.'
        )}
      </p>
      <div className='grid gap-3 lg:grid-cols-2'>
        {metrics.map((metric) => (
          <ModelMetricChart
            key={metric.key}
            title={`${metric.label} · P${props.percentile}`}
            unit={metric.unit}
            points={hours.map((point) => {
              const value = percentileValue(
                'percentiles' in point ? point : undefined,
                metric.key,
                props.percentile
              )
              return {
                ts: point.ts,
                series: `P${props.percentile}`,
                value: Number.isFinite(value) ? value : null,
              }
            })}
          />
        ))}
      </div>
    </div>
  )
}
