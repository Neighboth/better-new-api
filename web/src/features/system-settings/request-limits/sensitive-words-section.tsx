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
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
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
  SensitiveWords: z.string().optional(),
  ModerationEnabled: z.boolean(),
  ModerationModels: z.string().optional(),
  ModerationPassThroughEnabled: z.boolean().optional(),
  ModerationExemptModels: z.string().optional(),
  ModerationExemptGroups: z.string().optional(),
  ModerationExemptUsers: z.string().optional(),
  SensitiveExemptModels: z.string().optional(),
  SensitiveExemptGroups: z.string().optional(),
  SensitiveExemptUsers: z.string().optional(),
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
  const { modelOptions, modelEmptyText } = useSiteModelOptions()
  const groups = useQuery({
    queryKey: ['admin-group-list'],
    queryFn: async () => {
      const response = await api.get<{ data: string[] }>('/api/group/')
      return response.data.data ?? []
    },
    staleTime: 60_000,
  })
  const form = useForm<SensitiveFormValues>({
    resolver: zodResolver(sensitiveSchema),
    defaultValues,
  })

  useEffect(() => {
    form.reset(defaultValues)
  }, [defaultValues, form])

  const checkSensitiveEnabled = form.watch('CheckSensitiveEnabled')
  const moderationEnabled = form.watch('ModerationEnabled')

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
            saveLabel={t('Save moderation')}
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
          </div>

          {checkSensitiveEnabled && (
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
                      'Each line represents one keyword. Matching prompts are blocked before any request is sent upstream.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}

          {checkSensitiveEnabled && (
            <>
              <FormField
                control={form.control}
                name='SensitiveExemptModels'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Keyword filter exempt models')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        aria-label={t('Keyword filter exempt models')}
                        emptyText={modelEmptyText}
                        options={modelOptions}
                        selected={parseSettingList(field.value)}
                        onChange={(values) =>
                          field.onChange(JSON.stringify(values))
                        }
                        placeholder={t(
                          'Select models exempt from keyword filtering...'
                        )}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Requests for these models skip the sensitive keyword filter but still go through model-based moderation.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='SensitiveExemptGroups'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Keyword filter exempt groups')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        aria-label={t('Keyword filter exempt groups')}
                        options={(groups.data ?? []).map((group) => ({
                          value: group,
                          label: group,
                        }))}
                        selected={parseSettingList(field.value)}
                        onChange={(values) =>
                          field.onChange(JSON.stringify(values))
                        }
                        placeholder={t(
                          'Select groups exempt from keyword filtering...'
                        )}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Requests from these groups skip the sensitive keyword filter but still go through model-based moderation.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='SensitiveExemptUsers'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Keyword filter exempt users')}</FormLabel>
                    <FormControl>
                      <SettingsUserSelect
                        aria-label={t('Keyword filter exempt users')}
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
                        'These users skip the sensitive keyword filter but still go through model-based moderation.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </>
          )}
          <FormField
            control={form.control}
            name='ModerationEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Model-based moderation')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Checks prompts alongside generation. Flagged requests are stopped. Streaming output may arrive before the verdict and cannot be recalled; non-streaming output waits for the verdict.'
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

          {moderationEnabled && (
            <>
              <FormField
                control={form.control}
                name='ModerationModels'
                render={({ field }) => (
                  <FormItem data-settings-form-span='full'>
                    <FormLabel>{t('Moderation models')}</FormLabel>
                    <FormControl>
                      <MultiSelect
                        aria-label={t('Moderation models')}
                        emptyText={modelEmptyText}
                        options={modelOptions}
                        selected={parseSettingList(field.value)}
                        onChange={(values) => field.onChange(values.join('\n'))}
                        placeholder={t(
                          'Select moderation models in priority order...'
                        )}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Choose site models in priority order. On errors, the next model is tried; flagged prompts stop the request.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='ModerationPassThroughEnabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>
                        {t(
                          'Allow requests when the moderation provider is unavailable'
                        )}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Flagged content is always blocked. When enabled, upstream failures such as 429, 5xx, timeout, or an unreadable moderation verdict let the request continue unchecked. Disable to reject the request as moderation unavailable instead.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value ?? true}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </SettingsSwitchItem>
                )}
              />
            </>
          )}
          {moderationEnabled && (
            <>
              {(
                ['ModerationExemptModels', 'ModerationExemptGroups'] as const
              ).map((name) => (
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
                          aria-label={
                            name === 'ModerationExemptModels'
                              ? t('Exempt models')
                              : t('Exempt user groups')
                          }
                          emptyText={
                            name === 'ModerationExemptModels'
                              ? modelEmptyText
                              : undefined
                          }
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
                        />
                      </FormControl>
                      <FormDescription>
                        {name === 'ModerationExemptModels'
                          ? t(
                              'Requests for these models skip model-based moderation.'
                            )
                          : t(
                              'Requests from these user groups skip model-based moderation.'
                            )}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              ))}
              <FormField
                control={form.control}
                name='ModerationExemptUsers'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Exempt users')}</FormLabel>
                    <FormControl>
                      <SettingsUserSelect
                        aria-label={t('Exempt users')}
                        selected={parseSettingList(field.value)
                          .map(Number)
                          .filter((id) => Number.isSafeInteger(id) && id > 0)}
                        onChange={(values) =>
                          field.onChange(JSON.stringify(values))
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Exempt users skip model-based moderation.')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </>
          )}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
