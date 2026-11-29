import { Plus, Save, Trash2 } from 'lucide-react'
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
  parseModelTagsConfig,
  type CustomModelTag,
  type ModelTagsConfig,
} from '@/lib/console-content-config'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

interface ModelTagsSectionProps {
  enabled: boolean
  config: string
}

export function ModelTagsSection({ enabled, config }: ModelTagsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const parsed = useMemo(() => parseModelTagsConfig(config), [config])
  const [draftEnabled, setDraftEnabled] = useState<boolean | null>(null)
  const [draftConfig, setDraftConfig] = useState<ModelTagsConfig | null>(null)
  const [newTag, setNewTag] = useState('')
  const [newDesc, setNewDesc] = useState('')

  const isEnabled = draftEnabled ?? enabled
  const current = draftConfig ?? parsed
  const hasUnsaved = draftConfig !== null

  const updateDraft = (updater: (prev: ModelTagsConfig) => ModelTagsConfig) => {
    setDraftConfig((prev) => updater(prev ?? parsed))
  }

  const handleToggleBox = async (checked: boolean) => {
    try {
      await updateOption.mutateAsync({
        key: 'console_setting.model_tags_box_enabled',
        value: checked,
      })
      setDraftEnabled(checked)
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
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
        disabled_builtins: Array.from(nextDisabled),
      }
    })
  }

  const handleBuiltinDescriptionChange = (tag: string, description: string) => {
    updateDraft((prev) => ({
      ...prev,
      builtin_descriptions: {
        ...prev.builtin_descriptions,
        [tag]: description,
      },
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
    const item: CustomModelTag = {
      id: `custom-${Date.now()}`,
      tag: normalizedTag,
      description: newDesc.trim(),
      enabled: true,
    }
    updateDraft((prev) => ({
      ...prev,
      custom_tags: [...prev.custom_tags, item],
    }))
    setNewTag('')
    setNewDesc('')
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

  const handleSaveConfig = async () => {
    try {
      await updateOption.mutateAsync({
        key: 'console_setting.model_tags_config',
        value: JSON.stringify(current),
      })
      setDraftConfig(null)
      toast.success(t('Setting saved'))
    } catch {
      toast.error(t('Failed to save setting'))
    }
  }

  return (
    <div className='space-y-6'>
      <SettingsSection
        title={t('Model Tags Box')}
        description={t(
          'Configure the Model Suffix Tags box shown on the Overview dashboard. Built-in :online automatically hides when web search is disabled.'
        )}
        actions={
          <Button
            size='sm'
            onClick={handleSaveConfig}
            disabled={!hasUnsaved || updateOption.isPending}
          >
            <Save className='mr-1.5 size-4' />
            {t('Save')}
          </Button>
        }
      >
        <SettingsSwitchField
          label={t('Enable Model Tags Box')}
          description={t(
            'Display available model suffix tags and descriptions on the user Overview dashboard.'
          )}
          checked={isEnabled}
          onCheckedChange={handleToggleBox}
          disabled={updateOption.isPending}
        />

        <div className='space-y-3 pt-2'>
          <Label className='text-sm font-medium'>{t('Built-in tags')}</Label>
          <div className='space-y-2.5'>
            {BUILTIN_MODEL_TAGS.map((spec) => {
              const enabledTag = !current.disabled_builtins.includes(spec.tag)
              return (
                <div
                  key={spec.tag}
                  className='bg-muted/25 flex flex-col gap-2.5 rounded-xl border p-3.5 sm:flex-row sm:items-center'
                >
                  <div className='flex items-center gap-2.5 sm:w-44 shrink-0'>
                    <Switch
                      checked={enabledTag}
                      onCheckedChange={(checked) =>
                        handleToggleBuiltin(spec.tag, checked)
                      }
                    />
                    <span className='bg-primary/10 text-primary rounded-md px-2 py-0.5 font-mono text-xs font-semibold'>
                      {spec.tag}
                    </span>
                    {spec.requiresWebSearch && (
                      <Badge variant='secondary' className='text-[10px]'>
                        {t('Web Search')}
                      </Badge>
                    )}
                  </div>
                  <Input
                    value={current.builtin_descriptions[spec.tag] ?? ''}
                    onChange={(e) =>
                      handleBuiltinDescriptionChange(spec.tag, e.target.value)
                    }
                    placeholder={t(spec.defaultDescriptionKey)}
                    className='flex-1'
                  />
                </div>
              )
            })}
          </div>
        </div>

        <div className='space-y-3 pt-3'>
          <Label className='text-sm font-medium'>{t('Custom tags')}</Label>
          {current.custom_tags.length > 0 && (
            <div className='space-y-2.5'>
              {current.custom_tags.map((item) => (
                <div
                  key={item.id}
                  className='bg-muted/25 flex flex-col gap-2.5 rounded-xl border p-3.5 sm:flex-row sm:items-center'
                >
                  <div className='flex items-center gap-2.5 sm:w-44 shrink-0'>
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
                    value={item.description}
                    onChange={(e) =>
                      handleUpdateCustomTag(item.id, {
                        description: e.target.value,
                      })
                    }
                    placeholder={t('Description')}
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
              value={newDesc}
              onChange={(e) => setNewDesc(e.target.value)}
              placeholder={t('Describe what this model tag does')}
            />
            <Button type='button' variant='outline' onClick={handleAddCustomTag}>
              <Plus className='mr-1.5 size-4' />
              {t('Add tag')}
            </Button>
          </div>
        </div>
      </SettingsSection>
    </div>
  )
}
