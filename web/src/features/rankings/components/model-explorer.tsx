import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import type { ModelRanking } from '../types'
import { ModelLeaderboard, type RankingMetric } from './model-leaderboard'

const pageSize = 20

export function ModelExplorer(props: { rows: ModelRanking[] }) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const [metric, setMetric] = useState<RankingMetric>('total_tokens')
  const [limit, setLimit] = useState(pageSize)
  const options = [
    ['total_tokens', t('Tokens')],
    ['requests', t('Requests')],
    ['avg_tokens', t('avg/request')],
  ] as const
  const ranked = useMemo(() => {
    if (metric === 'total_tokens') return props.rows
    return [...props.rows]
      .sort((a, b) => b[metric] - a[metric] || a.rank - b.rank)
      .map((row, index) => ({ ...row, rank: index + 1 }))
  }, [metric, props.rows])
  const query = search.trim().toLowerCase()
  const matches = query
    ? ranked.filter(
        (row) =>
          row.model_name.toLowerCase().includes(query) ||
          row.display_name?.toLowerCase().includes(query) ||
          row.vendor.toLowerCase().includes(query)
      )
    : ranked

  return (
    <div className='space-y-3 px-4 pt-2 pb-4 sm:px-5'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div
          role='group'
          aria-label={t('LLM Leaderboard')}
          className='bg-muted flex flex-wrap gap-1 rounded-lg p-1'
        >
          {options.map(([key, label]) => (
            <Button
              type='button'
              key={key}
              size='sm'
              variant={metric === key ? 'outline' : 'ghost'}
              aria-pressed={metric === key}
              onClick={() => {
                setMetric(key)
                setLimit(pageSize)
              }}
            >
              {label}
            </Button>
          ))}
        </div>
        <Input
          type='search'
          className='w-full sm:max-w-xs'
          aria-label={t('Search models or vendors')}
          placeholder={t('Search models or vendors')}
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            setLimit(pageSize)
          }}
        />
      </div>
      {matches.length === 0 ? (
        <p
          role='status'
          className='text-muted-foreground py-8 text-center text-sm'
        >
          {t('No models match the selected filters')}
        </p>
      ) : (
        <ModelLeaderboard rows={matches} metric={metric} limit={limit} />
      )}
      {matches.length > limit && (
        <Button
          type='button'
          className='w-full'
          variant='outline'
          onClick={() => setLimit(limit + pageSize)}
        >
          {t('See more')} ({limit}/{matches.length})
        </Button>
      )}
      <details className='text-muted-foreground border-t pt-3 text-xs leading-relaxed'>
        <summary className='text-foreground cursor-pointer font-medium'>
          {t('Methodology')}
        </summary>
        <p className='mt-2'>
          {t(
            'Share is based on all tokens on this site. Growth compares token volume with the previous equal period. New means no previous usage.'
          )}
        </p>
        <p>
          {t(
            'Search and sorting apply to the top 1,000 models by tokens. The average is tokens per recorded request.'
          )}
        </p>
      </details>
    </div>
  )
}
