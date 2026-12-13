import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'

import { fields, parseWindows, type Rule } from './model-windows'

export function ModelWindowEditor(props: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation()
  const rules = parseWindows(props.value)
  const [keys, setKeys] = useState(() => rules?.map((_, i) => i) ?? [])
  const { modelOptions, modelEmptyText } = useSiteModelOptions(
    Boolean(rules?.length)
  )
  if (!rules) {
    return (
      <p role='alert'>
        {t('Invalid JSON format or values out of allowed range')}
      </p>
    )
  }
  const labels = {
    seconds: t('seconds'),
    requests: t('Requests'),
    input: t('Input tokens'),
    output: t('Output tokens'),
    total: t('Total tokens'),
  }
  const update = (index: number, patch: Partial<Rule>) =>
    props.onChange(
      JSON.stringify(
        rules.map((r, i) => (i === index ? { ...r, ...patch } : r))
      )
    )
  return (
    <div className='space-y-3'>
      <h3 className='font-medium'>{t('Model quotas')}</h3>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Each rule is active independently. Models matching the list or regex share a fixed window per account. Any positive limit can block a request. Zero disables that limit.'
        )}
      </p>
      {rules.map((rule, index) => (
        <fieldset
          key={keys[index] ?? `loaded-${index}`}
          className='grid min-w-0 gap-3 rounded-xl border p-3 sm:grid-cols-2'
        >
          <label>
            {t('Group')}
            <Input
              aria-label={t('Group')}
              value={rule.group}
              onChange={(e) => update(index, { group: e.target.value })}
            />
          </label>
          <label>
            {t('Regex')}
            <Input
              aria-label={t('Regex')}
              value={rule.regex}
              onChange={(e) => update(index, { regex: e.target.value })}
            />
          </label>
          <div className='sm:col-span-2'>
            {t('Models')}
            <MultiSelect
              aria-label={t('Models')}
              options={modelOptions}
              selected={rule.models}
              emptyText={modelEmptyText}
              placeholder={t('Select items...')}
              onChange={(models) => update(index, { models })}
            />
          </div>
          {fields.map((key) => (
            <label key={key}>
              {labels[key]}
              <Input
                type='number'
                min={key === 'seconds' ? 1 : 0}
                step={1}
                aria-label={labels[key]}
                value={rule[key] || ''}
                placeholder='0'
                onChange={(e) =>
                  update(index, { [key]: Number(e.target.value) })
                }
              />
            </label>
          ))}
          <Button
            type='button'
            variant='outline'
            className='self-end'
            onClick={() => {
              setKeys(keys.filter((_, i) => i !== index))
              props.onChange(
                JSON.stringify(rules.filter((_, i) => i !== index))
              )
            }}
          >
            {t('Remove')}
          </Button>
        </fieldset>
      ))}
      <Button
        type='button'
        variant='outline'
        disabled={rules.length >= 128}
        onClick={() => {
          setKeys([...keys, Math.max(-1, ...keys) + 1])
          props.onChange(
            JSON.stringify([
              ...rules,
              {
                group: '',
                models: [],
                regex: '',
                seconds: 60,
                requests: 0,
                input: 0,
                output: 0,
                total: 0,
              },
            ])
          )
        }}
      >
        {t('Add rule')}
      </Button>
    </div>
  )
}
