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
import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import { MultiSelect } from '@/components/multi-select'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { getAllModels } from '@/features/channels/api'
import { api } from '@/lib/api'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { SettingsUserSelect } from '../components/settings-user-select'
import { useUpdateOption } from '../hooks/use-update-option'
import { parseSettingList } from '../lib/setting-lists'

const sensitiveSchema = z.object({
  CheckSensitiveEnabled: z.boolean(),
  CheckSensitiveOnPromptEnabled: z.boolean(),
  SensitiveWords: z.string().optional(),
  ModerationEnabled: z.boolean(),
  ModerationModels: z.string().optional(),
  ModerationExemptModels: z.string().optional(),
  ModerationExemptGroups: z.string().optional(),
  ModerationExemptUsers: z.string().optional(),
})

type SensitiveFormValues = z.infer<typeof sensitiveSchema>

type SensitiveWordsSectionProps = {
  defaultValues: SensitiveFormValues
}

export function SensitiveWordsSection({
  defaultValues,
}: SensitiveWordsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const models = useQuery({
    queryKey: ['all-models-moderation'],
    queryFn: getAllModels,
    staleTime: 60_000,
  })
  const groups = useQuery({
    queryKey: ['admin-group-list'],
    queryFn: async () => {
      const response = await api.get<{ data: string[] }>('/api/group/')
      return response.data.data ?? []
    },
    staleTime: 60_000,
  })
  const modelOptions = (models.data?.data ?? []).map((model) => ({
    value: model.id,
    label: model.id,
  }))
  const form = useForm<SensitiveFormValues>({
    resolver: zodResolver(sensitiveSchema),
    defaultValues,
  })

  useEffect(() => {
    form.reset(defaultValues)
  }, [defaultValues, form])

  const onSubmit = async (values: SensitiveFormValues) => {
    const updates = Object.entries(values).filter(
      ([key, value]) =>
        value !== defaultValues[key as keyof SensitiveFormValues]
    )

    for (const [key, value] of updates) {
      await updateOption.mutateAsync({ key, value: value ?? '' })
    }
  }

  return (
    <SettingsSection title={t('Moderation')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save moderation'
          />
          <div className='space-y-4'>
            <FormField
              control={form.control}
              name='CheckSensitiveEnabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Sensitive keyword filter')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Blocks matching keywords before any request is sent upstream. Independent of model-based moderation.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />

            <FormField
              control={form.control}
              name='CheckSensitiveOnPromptEnabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Inspect user prompts')}</FormLabel>
                    <FormDescription>
                      {t(
                        'When enabled, prompts are scanned before reaching upstream models.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />
          </div>

          <FormField
            control={form.control}
            name='SensitiveWords'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Blocked keywords')}</FormLabel>
                <FormControl>
                  <Textarea
                    rows={12}
                    placeholder={t('Enter one keyword per line')}
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Each line represents one keyword. Leave blank to disable the list but keep the switch states.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />

          <FormField
            control={form.control}
            name='ModerationEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Model-based moderation')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Checks prompts while the upstream model runs. Flagged requests are stopped immediately; output is withheld until moderation finishes.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />

          <FormField
            control={form.control}
            name='ModerationModels'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Moderation models')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    options={modelOptions}
                    selected={parseSettingList(field.value)}
                    onChange={(values) => field.onChange(values.join('\n'))}
                    placeholder={t(
                      'Select moderation models in priority order...'
                    )}
                    allowCreate
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Models are tried in order. On 429, 5xx, timeout, or an unreadable answer the next model is used. If every model fails, the request is allowed through unchecked.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          {(['ModerationExemptModels', 'ModerationExemptGroups'] as const).map(
            (name) => (
              <FormField
                key={name}
                control={form.control}
                name={name}
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {name === 'ModerationExemptModels'
                        ? t('Exempt models')
                        : t('Exempt user groups')}
                    </FormLabel>
                    <FormControl>
                      <MultiSelect
                        options={
                          name === 'ModerationExemptModels'
                            ? modelOptions
                            : (groups.data ?? []).map((group) => ({
                                value: group,
                                label: group,
                              }))
                        }
                        selected={parseSettingList(field.value)}
                        onChange={(values) =>
                          field.onChange(JSON.stringify(values))
                        }
                        allowCreate
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )
          )}
          <FormField
            control={form.control}
            name='ModerationExemptUsers'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Exempt users')}</FormLabel>
                <FormControl>
                  <SettingsUserSelect
                    selected={parseSettingList(field.value)
                      .map(Number)
                      .filter((id) => Number.isSafeInteger(id) && id > 0)}
                    onChange={(values) =>
                      field.onChange(JSON.stringify(values))
                    }
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Exemptions skip both sensitive keyword filtering and model-based moderation.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
