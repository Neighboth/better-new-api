import { useTranslation } from 'react-i18next'

export function VideoResolutionPrices({
  prices,
  groupRatio = 1,
}: {
  prices?: Record<string, number>
  groupRatio?: number
}) {
  const { t } = useTranslation()
  const rows = Object.entries(prices ?? {}).sort(
    ([a], [b]) => parseInt(a) - parseInt(b)
  )
  if (!rows.length) return null
  return (
    <section
      className='mt-3 min-w-0 space-y-2'
      aria-label={t('Video prices by resolution (USD/s)')}
    >
      <h4 className='text-muted-foreground text-xs font-medium'>
        {t('Video prices by resolution (USD/s)')}
      </h4>
      <dl className='divide-border divide-y text-xs'>
        {rows.map(([resolution, price]) => (
          <div
            key={resolution}
            className='flex items-center justify-between gap-3 py-1.5'
          >
            <dt>{resolution === '2160p' ? '4K / 2160p' : resolution}</dt>
            <dd className='font-mono tabular-nums'>
              ${Number((price * groupRatio).toFixed(6))} / {t('second')}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
