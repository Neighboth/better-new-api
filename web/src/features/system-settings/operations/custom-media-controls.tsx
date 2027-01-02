import { nanoid } from 'nanoid'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import type { StudioCustomControl } from '@/features/playground/types'

export type EditableStudioControl = StudioCustomControl & {
  _optionsText?: string
}

export function CustomMediaControls(props: {
  value: EditableStudioControl[]
  onChange: (value: EditableStudioControl[]) => void
}) {
  const { t } = useTranslation()
  const update = (id: string, patch: Partial<EditableStudioControl>) =>
    props.onChange(
      props.value.map((control) =>
        control.id === id ? { ...control, ...patch } : control
      )
    )
  return (
    <div className='space-y-3'>
      <Label>{t('Custom API controls')}</Label>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Add a selectable parameter such as FPS. Option values are JSON; only configured values can be submitted. Core billing, routing and authentication fields are protected.'
        )}
      </p>
      {props.value.map((control) => {
        const text =
          control._optionsText ?? JSON.stringify(control.options, null, 2)
        let invalid = false
        try {
          const parsed = JSON.parse(text)
          invalid =
            !Array.isArray(parsed) ||
            parsed.length === 0 ||
            parsed.some(
              (option: unknown) =>
                !option ||
                typeof option !== 'object' ||
                !('label' in option) ||
                typeof option.label !== 'string' ||
                !('value' in option)
            )
        } catch {
          invalid = true
        }
        return (
          <div key={control.id} className='space-y-2 rounded-lg border p-3'>
            <div className='grid gap-2 sm:grid-cols-3'>
              <label className='space-y-1 text-xs'>
                {t('Display label')}
                <Input
                  value={control.label}
                  onChange={(event) =>
                    update(control.id, { label: event.target.value })
                  }
                />
              </label>
              <label className='space-y-1 text-xs'>
                {t('API field name')}
                <Input
                  value={control.name}
                  onChange={(event) =>
                    update(control.id, { name: event.target.value })
                  }
                  placeholder='fps'
                />
              </label>
              <div className='space-y-1 text-xs'>
                <Label>{t('Send as')}</Label>
                <Select
                  value={control.target}
                  onValueChange={(value) =>
                    update(control.id, {
                      target: value === 'header' ? 'header' : 'body',
                    })
                  }
                >
                  <SelectTrigger aria-label={t('Send as')}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='body'>{t('JSON parameter')}</SelectItem>
                    <SelectItem value='header'>{t('HTTP header')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
            <label className='space-y-1 text-xs'>
              {t('Selectable options (JSON)')}
              <Textarea
                value={text}
                aria-invalid={invalid}
                onChange={(event) =>
                  update(control.id, { _optionsText: event.target.value })
                }
                rows={4}
                className='font-mono'
              />
            </label>
            {invalid && (
              <p role='alert' className='text-destructive text-xs'>
                {t('Enter an array of options with label and value fields.')}
              </p>
            )}
            <Button
              variant='ghost'
              type='button'
              size='sm'
              onClick={() =>
                props.onChange(
                  props.value.filter((entry) => entry.id !== control.id)
                )
              }
            >
              {t('Remove control')}
            </Button>
          </div>
        )
      })}
      <Button
        type='button'
        variant='outline'
        size='sm'
        disabled={props.value.length >= 20}
        onClick={() =>
          props.onChange([
            ...props.value,
            {
              id: nanoid(),
              label: 'FPS',
              target: 'body',
              name: 'fps',
              options: [
                { label: '24', value: 24 },
                { label: '30', value: 30 },
              ],
            },
          ])
        }
      >
        {t('Add custom control')}
      </Button>
    </div>
  )
}
