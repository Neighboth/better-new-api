import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  CONTENT_LOCALE_LABELS,
  normalizeContentLocale,
  SUPPORTED_CONTENT_LOCALES,
  type ContentLocale,
  type ContentTranslations,
} from '@/lib/console-content-config'

interface ContentTranslationsEditorProps {
  value: ContentTranslations
  onChange: (value: ContentTranslations) => void
  fields: { key: string; label: string; maxLength: number }[]
}

export function ContentTranslationsEditor(
  props: ContentTranslationsEditorProps
) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const [locale, setLocale] = useState<ContentLocale>(() =>
    normalizeContentLocale(i18n.language)
  )

  return (
    <fieldset className='space-y-3 rounded-lg border p-3'>
      <legend className='px-1 text-sm font-medium'>{t('Translation')}</legend>
      <Label htmlFor={`${id}-language`}>{t('Editing language')}</Label>
      <select
        id={`${id}-language`}
        value={locale}
        onChange={(event) => setLocale(event.target.value as ContentLocale)}
        className='border-input bg-background h-8 w-full rounded-lg border px-2 text-sm'
      >
        {SUPPORTED_CONTENT_LOCALES.map((language) => (
          <option key={language} value={language}>
            {CONTENT_LOCALE_LABELS[language]}
          </option>
        ))}
      </select>
      <p id={`${id}-help`} className='text-muted-foreground text-xs'>
        {t('Leave translations empty to use English or the original content.')}
      </p>
      {props.fields.map((field) => (
        <div key={field.key} className='space-y-2'>
          <Label htmlFor={`${id}-${field.key}`}>
            {field.label} ({t('Translation')})
          </Label>
          <Textarea
            id={`${id}-${field.key}`}
            aria-describedby={`${id}-help`}
            rows={3}
            maxLength={field.maxLength}
            value={props.value[locale]?.[field.key] ?? ''}
            onChange={(event) =>
              props.onChange({
                ...props.value,
                [locale]: {
                  ...props.value[locale],
                  [field.key]: event.target.value,
                },
              })
            }
          />
        </div>
      ))}
    </fieldset>
  )
}
