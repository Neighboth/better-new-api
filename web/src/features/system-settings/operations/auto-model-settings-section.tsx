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
import { useQuery } from '@tanstack/react-query'
import { RotateCcw } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
import { api } from '@/lib/api'

import {
  SettingsDescription,
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

export type AutoModelSettingsDefaults = {
  enabled?: boolean
  routingModel?: string
  rankings?: Record<string, string[]>
  systemPrompt?: string
  defaultBudgetTokens?: number | string
}

type AutoModelMeta = {
  default_prompt: string
}

// Every placeholder the gateway fills in the routing prompt, with a short
// description shown under the prompt editor.
const PROMPT_PLACEHOLDERS = [
  {
    token: '{{candidates}}',
    description:
      'The candidate model list with each model’s live input/output price per 1M tokens (or fixed price per request).',
  },
  {
    token: '{{rankings}}',
    description:
      'The administrator’s ranking lists per task dimension, best first (for example coding: model-a > model-b).',
  },
  {
    token: '{{request_profile}}',
    description:
      'The detected request kind and task dimension, such as chat, image, audio or a coding task.',
  },
  {
    token: '{{preference}}',
    description:
      'The caller’s preference: fast, smart, cheap or balanced. Requests without a preference use balanced.',
  },
  {
    token: '{{budget}}',
    description:
      'The token budget (or “no limit”), the optional caller instruction and whether a budget cap applies.',
  },
  {
    token: '{{request}}',
    description:
      'The text of the request being routed (truncated at 4,000 characters).',
  },
] as const

export function AutoModelSettingsSection({
  defaultValues,
}: {
  defaultValues: AutoModelSettingsDefaults
}) {
  const { t } = useTranslation()
  const updateOptions = useUpdateOptionsBulk()

  const [enabled, setEnabled] = useState(defaultValues.enabled ?? false)
  const [routingModel, setRoutingModel] = useState(
    defaultValues.routingModel ?? ''
  )
  const [prompt, setPrompt] = useState(defaultValues.systemPrompt ?? '')
  const [promptTouched, setPromptTouched] = useState(
    Boolean(defaultValues.systemPrompt)
  )

  // The default prompt lives on the server so the card can show it when the
  // administrator never edited the prompt and the reset button restores it.
  const { data: meta } = useQuery({
    queryKey: ['auto-model-meta'],
    queryFn: async () => {
      const res = await api.get<{ success: boolean; data: AutoModelMeta }>(
        '/api/option/auto_model_meta'
      )
      return res.data.data
    },
    staleTime: 10 * 60_000,
  })

  const { modelOptions: siteModels } = useSiteModelOptions()
  const modelOptions = useMemo(() => {
    const options = siteModels.filter((model) => model.value !== 'auto')
    const current = routingModel.trim()
    if (current && !options.some((option) => option.value === current)) {
      return [...options, { value: current, label: current }]
    }
    return options
  }, [siteModels, routingModel])
  const routingModelOptions = useMemo(
    () => [{ value: '', label: t('None') }, ...modelOptions],
    [modelOptions, t]
  )

  const defaultPrompt = meta?.default_prompt ?? ''

  useEffect(() => {
    // An empty override means "the default prompt is in force": the field
    // shows that prompt, which is what the administrator edits.
    if (!promptTouched && defaultPrompt) {
      setPrompt(defaultPrompt)
    }
  }, [defaultPrompt, promptTouched])

  const save = async () => {
    const effectivePrompt = prompt.trim() === defaultPrompt.trim() ? '' : prompt
    try {
      await updateOptions.mutateAsync({
        'auto_model_setting.enabled': String(Boolean(enabled)),
        'auto_model_setting.routing_model': routingModel.trim(),
        'auto_model_setting.rankings': '{}',
        'auto_model_setting.system_prompt': effectivePrompt,
        'auto_model_setting.default_budget_tokens': '0',
      })
      toast.success(t('Auto model settings saved'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const resetPrompt = () => {
    setPrompt(defaultPrompt)
    setPromptTouched(false)
  }

  return (
    <SettingsSection title={t('Auto Model')}>
      <SettingsForm
        onSubmit={(event) => {
          event.preventDefault()
          void save()
        }}
      >
        <SettingsPageFormActions
          isSaving={updateOptions.isPending}
          onSave={() => void save()}
        />

        <SettingsSwitchItem>
          <SettingsSwitchContent>
            <Label>{t('Enable the auto model')}</Label>
            <SettingsDescription>
              {t(
                'Adds a model named "auto" to the catalogue. Every request that asks for it is routed to the best model of the task and billed as that model; the auto model itself has no price.'
              )}
            </SettingsDescription>
          </SettingsSwitchContent>
          <Switch
            checked={enabled}
            onCheckedChange={(checked) => setEnabled(checked)}
          />
        </SettingsSwitchItem>

        {enabled && (
          <>
            <div className='rounded-lg bg-amber-500/10 px-3 py-2 text-xs leading-relaxed text-amber-800 dark:text-amber-300'>
              {t(
                'The routing model is called internally by the gateway. Its cost is not charged to the user; the user only pays for the answering model selected by the route.'
              )}
            </div>

            <div className='max-w-xl space-y-1.5'>
              <Label
                className='text-sm font-medium'
                htmlFor='auto-model-routing-model'
              >
                {t('Routing model')}
              </Label>
              <Combobox
                id='auto-model-routing-model'
                options={routingModelOptions}
                value={routingModel}
                onValueChange={(next) => setRoutingModel(next ?? '')}
                placeholder={t('Search models...')}
                emptyText={t('No matching items')}
                className='w-full'
              />
              <SettingsDescription>
                {t(
                  'Model that reads the request and returns the ID of the model that should answer it. When unset, the gateway uses its built-in fallback.'
                )}
              </SettingsDescription>
            </div>

            <div className='space-y-2'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='min-w-0'>
                  <Label
                    className='text-sm font-medium'
                    htmlFor='auto-model-system-prompt'
                  >
                    {t('Routing system prompt')}
                  </Label>
                  <SettingsDescription>
                    {t(
                      'The prompt the routing model reads. The gateway fills the placeholders: {{candidates}}, {{rankings}}, {{request_profile}}, {{preference}}, {{budget}}, {{request}}. It must tell the model to return only one model ID from the candidate list.'
                    )}
                  </SettingsDescription>
                </div>
                <Button
                  onClick={resetPrompt}
                  size='sm'
                  type='button'
                  variant='outline'
                >
                  <RotateCcw className='mr-1 size-3.5' />
                  {t('Reset to the default prompt')}
                </Button>
              </div>
              <Textarea
                id='auto-model-system-prompt'
                className='font-mono text-xs'
                onChange={(event) => {
                  setPrompt(event.target.value)
                  setPromptTouched(true)
                }}
                rows={14}
                value={prompt}
              />
              <div className='space-y-1.5 rounded-lg border p-3 text-xs'>
                <p className='font-medium'>{t('Available placeholders')}</p>
                <ul className='grid gap-1.5 sm:grid-cols-2'>
                  {PROMPT_PLACEHOLDERS.map((item) => (
                    <li key={item.token} className='flex min-w-0 gap-1.5'>
                      <code className='bg-muted shrink-0 rounded px-1 py-0.5 font-mono text-[11px]'>
                        {item.token}
                      </code>
                      <span className='text-muted-foreground'>
                        {t(item.description)}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            </div>
          </>
        )}
      </SettingsForm>
    </SettingsSection>
  )
}
