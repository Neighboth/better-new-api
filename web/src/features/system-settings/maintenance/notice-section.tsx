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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Textarea } from '@/components/ui/textarea'
import { parseContentTranslations } from '@/lib/console-content-config'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { ContentTranslationsEditor } from '../content/content-translations-editor'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

const noticeSchema = z.object({
  Notice: z.string().optional(),
  translations: z.record(
    z.string(),
    z.object({ content: z.string().max(65536).optional() })
  ),
})

type NoticeFormValues = z.infer<typeof noticeSchema>

type NoticeSectionProps = {
  defaultValue: string
  defaultTranslations?: string
}

export function NoticeSection({
  defaultValue,
  defaultTranslations = '{}',
}: NoticeSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOptionsBulk()
  const form = useForm<NoticeFormValues>({
    resolver: zodResolver(noticeSchema),
    defaultValues: {
      Notice: defaultValue ?? '',
      translations: parseContentTranslations(defaultTranslations),
    },
  })

  useEffect(() => {
    form.reset({
      Notice: defaultValue ?? '',
      translations: parseContentTranslations(defaultTranslations),
    })
  }, [defaultValue, defaultTranslations, form])

  const onSubmit = (values: NoticeFormValues) => {
    const normalized = values.Notice ?? ''
    const translations = JSON.stringify(values.translations)
    if (
      normalized === (defaultValue ?? '') &&
      translations ===
        JSON.stringify(parseContentTranslations(defaultTranslations))
    ) {
      return
    }
    updateOption.mutate({
      Notice: normalized,
      NoticeTranslations: translations,
    })
  }

  return (
    <SettingsSection title={t('System Notice')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save notice'
          />
          {updateOption.isError && (
            <p role='alert' className='text-destructive text-sm'>
              {t('Failed to update setting')}
            </p>
          )}
          <FormField
            control={form.control}
            name='Notice'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Announcement content')}</FormLabel>
                <FormControl>
                  <Textarea
                    rows={8}
                    placeholder={t(
                      'Planned maintenance on Friday at 22:00 UTC...'
                    )}
                    {...field}
                  />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='translations'
            render={({ field }) => (
              <FormItem>
                <ContentTranslationsEditor
                  value={field.value}
                  onChange={field.onChange}
                  fields={[
                    {
                      key: 'content',
                      label: t('Announcement content'),
                      maxLength: 65536,
                    },
                  ]}
                />
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
