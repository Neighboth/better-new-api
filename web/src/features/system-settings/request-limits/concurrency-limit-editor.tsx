import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

export function ConcurrencyLimitEditor(props: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const [group, setGroup] = useState('')
  const [limit, setLimit] = useState('0')
  const parsedLimit = Number(limit)
  let groups: Record<string, number> = {}
  try {
    const parsed: unknown = JSON.parse(props.value || '{}')
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      groups = Object.fromEntries(
        Object.entries(parsed).filter(
          ([, value]) =>
            typeof value === 'number' &&
            Number.isInteger(value) &&
            value >= 0 &&
            value <= 100000
        )
      )
    }
  } catch {
    // A valid empty configuration can replace invalid legacy data.
  }
  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap gap-2'>
        <Input
          aria-label={t('Group Name')}
          placeholder={t('Group Name')}
          maxLength={191}
          value={group}
          onChange={(event) => setGroup(event.target.value)}
          className='min-w-32 flex-1'
        />
        <Input
          aria-label={t('Concurrent requests')}
          type='number'
          min={0}
          max={100000}
          value={limit}
          onChange={(event) => setLimit(event.target.value)}
          className='w-28'
        />
        <Button
          type='button'
          disabled={
            !group.trim() ||
            !limit.trim() ||
            !Number.isInteger(parsedLimit) ||
            parsedLimit < 0 ||
            parsedLimit > 100000
          }
          onClick={() => {
            props.onChange(
              JSON.stringify({ ...groups, [group.trim()]: parsedLimit })
            )
            setGroup('')
          }}
        >
          <Plus className='size-4' />
          {t('Add group')}
        </Button>
      </div>
      <div className='overflow-x-auto rounded-md border'>
        <table className='w-full text-sm'>
          <thead>
            <tr className='border-b text-start'>
              <th className='p-2 text-start'>{t('Group Name')}</th>
              <th className='p-2 text-start'>{t('Concurrent requests')}</th>
              <th className='w-12' />
            </tr>
          </thead>
          <tbody>
            {Object.entries(groups).map(([name, value]) => (
              <tr key={name} className='border-b last:border-0'>
                <td className='p-2'>{name}</td>
                <td className='p-2'>
                  <Input
                    aria-label={`${t('Concurrent requests')} · ${name}`}
                    type='number'
                    min={0}
                    max={100000}
                    value={value}
                    onChange={(event) => {
                      const next = Number(event.target.value)
                      if (
                        !Number.isInteger(next) ||
                        next < 0 ||
                        next > 100000
                      ) {
                        return
                      }
                      props.onChange(
                        JSON.stringify({
                          ...groups,
                          [name]: next,
                        })
                      )
                    }}
                  />
                </td>
                <td className='p-2'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon'
                    aria-label={`${t('Delete')} · ${name}`}
                    onClick={() => {
                      const next = { ...groups }
                      delete next[name]
                      props.onChange(JSON.stringify(next))
                    }}
                  >
                    <Trash2 className='size-4' />
                  </Button>
                </td>
              </tr>
            ))}
            {Object.keys(groups).length === 0 && (
              <tr>
                <td colSpan={3} className='text-muted-foreground p-3'>
                  {t('All groups inherit the default concurrency limit.')}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  )
}
