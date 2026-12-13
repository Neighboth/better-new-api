import { Globe, Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  BUILTIN_MODEL_TAGS,
  CONTENT_LOCALE_LABELS,
  SUPPORTED_CONTENT_LOCALES,
  normalizeContentLocale,
  parseModelTagsConfig,
  type ContentLocale,
  type CustomModelTag,
  type ModelTagsConfig,
} from '@/lib/console-content-config'
import { cn } from '@/lib/utils'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'

interface ModelTagsSectionProps {
  enabled: boolean
  config: string
}

export function ModelTagsSection({ enabled, config }: ModelTagsSectionProps) {
  const { t, i18n } = useTranslation()
  const updateOption = useUpdateOptionsBulk()
  const parsed = useMemo(() => parseModelTagsConfig(config), [config])
  const [draftEnabled, setDraftEnabled] = useState<boolean | null>(null)
  const [draftConfig, setDraftConfig] = useState<ModelTagsConfig | null>(null)
  const [activeLocale, setActiveLocale] = useState<ContentLocale>(() =>
    normalizeContentLocale(i18n.language)
  )
  const [newTag, setNewTag] = useState('')
  const [newDescriptions, setNewDescriptions] = useState<
    Partial<Record<ContentLocale, string>>
  >({})

  const isEnabled = draftEnabled ?? enabled
  const current = draftConfig ?? parsed
  const hasUnsaved =
    draftConfig !== null || (draftEnabled !== null && draftEnabled !== enabled)

  const updateDraft = (updater: (prev: ModelTagsConfig) => ModelTagsConfig) => {
    setDraftConfig((prev) => updater(prev ?? parsed))
  }

  const handleToggleBuiltin = (tag: string, checked: boolean) => {
    updateDraft((prev) => {
      const nextDisabled = new Set(prev.disabled_builtins)
      if (checked) {
        nextDisabled.delete(tag)
      } else {
        nextDisabled.add(tag)
      }
      return {
        ...prev,
        disabled_builtins: [...nextDisabled],
      }
    })
  }

  const getBuiltinDescription = (tag: string): string => {
    const map = current.builtin_descriptions_i18n[tag]
    if (map && typeof map[activeLocale] === 'string') {
      return map[activeLocale]
    }
    if (activeLocale === 'en') {
      return current.builtin_descriptions[tag] ?? ''
    }
    return ''
  }

  const handleBuiltinDescriptionChange = (tag: string, description: string) => {
    updateDraft((prev) => {
      const existingTagMap = { ...prev.builtin_descriptions_i18n[tag] }
      if (description.trim()) {
        existingTagMap[activeLocale] = description
      } else {
        delete existingTagMap[activeLocale]
      }
      const nextFallback = { ...prev.builtin_descriptions }
      if (activeLocale === 'en') {
        nextFallback[tag] = description
      }
      return {
        ...prev,
        builtin_descriptions: nextFallback,
        builtin_descriptions_i18n: {
          ...prev.builtin_descriptions_i18n,
          [tag]: existingTagMap,
        },
      }
    })
  }

  const getCustomDescription = (item: CustomModelTag): string => {
    const map = item.descriptions_i18n
    if (map && typeof map[activeLocale] === 'string') {
      return map[activeLocale]
    }
    if (activeLocale === 'en') {
      return item.description ?? ''
    }
    return ''
  }

  const handleCustomDescriptionChange = (id: string, description: string) => {
    updateDraft((prev) => ({
      ...prev,
      custom_tags: prev.custom_tags.map((item) => {
        if (item.id !== id) return item
        const nextMap = { ...item.descriptions_i18n }
        if (description.trim()) {
          nextMap[activeLocale] = description
        } else {
          delete nextMap[activeLocale]
        }
        return {
          ...item,
          description: activeLocale === 'en' ? description : item.description,
          descriptions_i18n: nextMap,
        }
      }),
    }))
  }

  const handleAddCustomTag = () => {
    const cleanedTag = newTag.trim()
    if (!cleanedTag) {
      toast.error(t('Tag name is required'))
      return
    }
    const normalizedTag = cleanedTag.startsWith(':')
      ? cleanedTag
      : `:${cleanedTag}`
    const descriptions: Record<string, string> = {}
    for (const locale of SUPPORTED_CONTENT_LOCALES) {
      const text = newDescriptions[locale]?.trim()
      if (text) descriptions[locale] = text
    }
    const item: CustomModelTag = {
      id: `custom-${Date.now()}`,
      tag: normalizedTag,
      description: descriptions.en ?? '',
      descriptions_i18n: descriptions,
      enabled: true,
    }
    updateDraft((prev) => ({
      ...prev,
      custom_tags: [...prev.custom_tags, item],
    }))
    setNewTag('')
    setNewDescriptions({})
  }

  const handleUpdateCustomTag = (
    id: string,
    patch: Partial<CustomModelTag>
  ) => {
    updateDraft((prev) => ({
      ...prev,
      custom_tags: prev.custom_tags.map((item) =>
        item.id === id ? { ...item, ...patch } : item
      ),
    }))
  }

  const handleRemoveCustomTag = (id: string) => {
    updateDraft((prev) => ({
      ...prev,
      custom_tags: prev.custom_tags.filter((item) => item.id !== id),
    }))
  }

  const handleSave = async () => {
    try {
      const changes: Record<string, boolean | string> = {}
      if (draftEnabled !== null && draftEnabled !== enabled) {
        changes['console_setting.model_tags_box_enabled'] = isEnabled
      }
      if (draftConfig !== null) {
        changes['console_setting.model_tags_config'] = JSON.stringify(current)
      }
      await updateOption.mutateAsync(changes)
      setDraftEnabled(null)
      setDraftConfig((latest) => (latest === draftConfig ? null : latest))
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
  }

  return (
    <div className='space-y-6'>
      <SettingsSection title={t('Model Tags Box')}>
        <SettingsPageFormActions
          onSave={handleSave}
          isSaving={updateOption.isPending}
          isSaveDisabled={!hasUnsaved}
        />

        <SettingsSwitchField
          label={t('Enable Model Tags Box')}
          description={t(
            'Display available model suffix tags and descriptions on the user Overview dashboard.'
          )}
          checked={isEnabled}
          onCheckedChange={(checked) => setDraftEnabled(checked)}
          disabled={updateOption.isPending}
        />

        <div className='bg-muted/30 flex flex-wrap items-center gap-2 rounded-xl border p-2.5'>
          <span className='text-muted-foreground inline-flex items-center gap-1.5 px-1.5 text-xs font-medium'>
            <Globe className='size-3.5' />
            {t('Editing language')}:
          </span>
          <div className='flex flex-wrap items-center gap-1'>
            {SUPPORTED_CONTENT_LOCALES.map((loc) => (
              <button
                key={loc}
                type='button'
                aria-pressed={activeLocale === loc}
                onClick={() => setActiveLocale(loc)}
                className={cn(
                  'cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                  activeLocale === loc
                    ? 'bg-primary text-primary-foreground shadow-xs'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground'
                )}
              >
                {CONTENT_LOCALE_LABELS[loc]}
              </button>
            ))}
          </div>
        </div>

        <div className='space-y-3 pt-1'>
          <Label className='text-sm font-medium'>{t('Built-in tags')}</Label>
          <div className='space-y-2.5'>
            {BUILTIN_MODEL_TAGS.map((spec) => {
              const enabledTag = !current.disabled_builtins.includes(spec.tag)
              return (
                <div
                  key={spec.tag}
                  className='bg-muted/25 flex flex-col gap-2.5 rounded-xl border p-3.5 sm:flex-row sm:items-center'
                >
                  <div className='flex shrink-0 items-center gap-2.5 sm:w-44'>
                    <Switch
                      checked={enabledTag}
                      onCheckedChange={(checked) =>
                        handleToggleBuiltin(spec.tag, checked)
                      }
                    />
                    <span className='rounded-md bg-red-600 px-2 py-0.5 font-mono text-xs font-semibold text-white dark:bg-red-500'>
                      {spec.tag}
                    </span>
                    {spec.requiresWebSearch && (
                      <Badge variant='secondary' className='text-[10px]'>
                        {t('Web Search')}
                      </Badge>
                    )}
                  </div>
                  <Input
                    value={getBuiltinDescription(spec.tag)}
                    onChange={(e) =>
                      handleBuiltinDescriptionChange(spec.tag, e.target.value)
                    }
                    placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t(spec.defaultDescriptionKey)}`}
                    className='flex-1'
                  />
                </div>
              )
            })}
          </div>
        </div>

        <div className='space-y-3 pt-2'>
          <Label className='text-sm font-medium'>{t('Custom tags')}</Label>
          {current.custom_tags.length > 0 && (
            <div className='space-y-2.5'>
              {current.custom_tags.map((item) => (
                <div
                  key={item.id}
                  className='bg-muted/25 flex flex-col gap-2.5 rounded-xl border p-3.5 sm:flex-row sm:items-center'
                >
                  <div className='flex shrink-0 items-center gap-2.5 sm:w-44'>
                    <Switch
                      checked={item.enabled}
                      onCheckedChange={(checked) =>
                        handleUpdateCustomTag(item.id, { enabled: checked })
                      }
                    />
                    <Input
                      value={item.tag}
                      onChange={(e) =>
                        handleUpdateCustomTag(item.id, { tag: e.target.value })
                      }
                      className='h-8 font-mono text-xs'
                    />
                  </div>
                  <Input
                    value={getCustomDescription(item)}
                    onChange={(e) =>
                      handleCustomDescriptionChange(item.id, e.target.value)
                    }
                    placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Description')}`}
                    className='flex-1'
                  />
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon'
                    className='text-destructive hover:text-destructive shrink-0'
                    onClick={() => handleRemoveCustomTag(item.id)}
                    aria-label={t('Delete')}
                  >
                    <Trash2 className='size-4' />
                  </Button>
                </div>
              ))}
            </div>
          )}

          <div className='bg-muted/15 grid grid-cols-1 gap-2.5 rounded-xl border border-dashed p-3.5 sm:grid-cols-[180px_1fr_auto]'>
            <Input
              value={newTag}
              onChange={(e) => setNewTag(e.target.value)}
              placeholder=':custom-tag'
              className='font-mono text-xs'
            />
            <Input
              value={newDescriptions[activeLocale] ?? ''}
              onChange={(e) =>
                setNewDescriptions({
                  ...newDescriptions,
                  [activeLocale]: e.target.value,
                })
              }
              placeholder={`${CONTENT_LOCALE_LABELS[activeLocale]}: ${t('Describe what this model tag does')}`}
            />
            <Button
              type='button'
              variant='outline'
              onClick={handleAddCustomTag}
            >
              <Plus className='mr-1.5 size-4' />
              {t('Add tag')}
            </Button>
          </div>
        </div>
      </SettingsSection>
    </div>
  )
}
