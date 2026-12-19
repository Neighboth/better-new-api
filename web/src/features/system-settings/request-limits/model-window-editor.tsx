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
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='font-medium'>{t('Model quotas')}</h3>
        <span className='text-muted-foreground text-xs'>
          {t('{{count}} rules configured', { count: rules.length })}
        </span>
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Each rule is active independently. Models matching the list or regex share a fixed window per account. Any positive limit can block a request. Zero disables that limit.'
        )}
      </p>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Rules require a group and either selected models or a regex. At least one limit must be greater than zero. The window is a fixed number of seconds; limits apply per account and group.'
        )}
      </p>
      {rules.length === 0 && (
        <p className='text-muted-foreground rounded-xl border border-dashed p-3 text-sm'>
          {t(
            'No model quota rules yet. Add a rule to limit requests or tokens for specific models per account.'
          )}
        </p>
      )}
      {rules.map((rule, index) => (
        <fieldset
          key={keys[index] ?? `loaded-${index}`}
          className='grid min-w-0 gap-3 rounded-xl border p-3 sm:grid-cols-2'
        >
          <legend className='px-1 text-sm font-medium'>
            {t('Rule {{index}}', { index: index + 1 })}
          </legend>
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
                max={key === 'seconds' ? 31536000 : 2147483647}
                step={1}
                aria-label={labels[key]}
                value={rule[key] || ''}
                placeholder={key === 'seconds' ? '60' : '0'}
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
            aria-label={t('Remove rule {{index}}', { index: index + 1 })}
            onClick={() => {
              setKeys(keys.filter((_, i) => i !== index))
              props.onChange(
                JSON.stringify(rules.filter((_, i) => i !== index))
              )
            }}
          >
            {t('Remove rule')}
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
