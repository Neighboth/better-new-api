import { VChart } from '@visactor/react-vchart'
import { useTranslation } from 'react-i18next'

import { useChartTheme } from '@/lib/use-chart-theme'
import { VCHART_OPTION } from '@/lib/vchart'

export type MetricChartPoint = {
  ts: number
  series: string
  value: number | null
}

/** The table is also the keyboard/screen-reader alternative to canvas marks. */
export function ModelMetricChart(props: {
  title: string
  points: MetricChartPoint[]
  percent?: boolean
  unit?: string
}) {
  const { t } = useTranslation()
  const { resolvedTheme, themeReady } = useChartTheme()
  const observed = props.points.filter(
    (point) => point.value !== null && Number.isFinite(point.value)
  )
  const values = props.points.map((point) => ({
    ...point,
    time: new Date(point.ts * 1000).toLocaleString(),
  }))
  return (
    <section
      aria-label={props.title}
      className='min-w-0 space-y-2 rounded-xl border p-3'
    >
      <h3 className='text-sm font-semibold'>{props.title}</h3>
      {observed.length === 0 ? (
        <p className='text-muted-foreground py-8 text-center text-sm'>
          {t('No measurements available')}
        </p>
      ) : (
        <>
          <div className='h-56 w-full sm:h-64' aria-hidden='true'>
            {themeReady && (
              <VChart
                option={VCHART_OPTION}
                spec={{
                  type: 'line',
                  background: 'transparent',
                  theme: resolvedTheme === 'dark' ? 'dark' : 'light',
                  data: [{ id: 'measurements', values }],
                  xField: 'time',
                  yField: 'value',
                  seriesField: 'series',
                  invalidType: 'break',
                  smooth: false,
                  point: { visible: true },
                  legends: { visible: true, orient: 'bottom' },
                  axes: [
                    { orient: 'bottom', label: { autoLimit: true } },
                    {
                      orient: 'left',
                      min: 0,
                      ...(props.percent ? { max: 100 } : {}),
                    },
                  ],
                }}
              />
            )}
          </div>
          <details className='text-xs'>
            <summary className='cursor-pointer'>{t('View chart data')}</summary>
            <div className='max-h-56 overflow-auto'>
              <table className='w-full text-left tabular-nums'>
                <caption className='sr-only'>{props.title}</caption>
                <thead>
                  <tr>
                    <th>{t('Time')}</th>
                    <th>{t('Metric')}</th>
                    <th>{t('Value')}</th>
                  </tr>
                </thead>
                <tbody>
                  {values.map((point) => (
                    <tr key={`${point.ts}:${point.series}`}>
                      <td className='pr-3'>{point.time}</td>
                      <th scope='row' className='pr-3 font-normal'>
                        {point.series}
                      </th>
                      <td>
                        {point.value === null
                          ? '—'
                          : `${point.value.toLocaleString(undefined, { maximumFractionDigits: 2 })}${props.unit ?? ''}`}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </details>
        </>
      )}
    </section>
  )
}
