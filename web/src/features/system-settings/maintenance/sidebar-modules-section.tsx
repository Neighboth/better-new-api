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
import { Palette, Tag } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import {
  SettingsControlChildren,
  SettingsForm,
  SettingsSwitchContent,
  SettingsControlGroup,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOptionsBulk } from '../hooks/use-update-option'
import {
  DEFAULT_SIDEBAR_TAG_COLOR,
  SIDEBAR_MODULES_DEFAULT,
  SIDEBAR_TAG_COLOR_PRESETS,
  SIDEBAR_TAG_LANGUAGES,
  type SidebarModulesAdminConfig,
  type SidebarModuleTagsConfig,
  getSidebarModuleTagForLang,
  normalizeSidebarTagColor,
  normalizeSidebarTagLang,
  serializeSidebarModulesAdmin,
  serializeSidebarModuleTags,
  setSidebarModuleTagForLang,
} from './config'

type SidebarModulesSectionProps = {
  config: SidebarModulesAdminConfig
  initialSerialized: string
  initialTags: SidebarModuleTagsConfig
  initialTagsSerialized: string
  initialTagColor: string
}

type SidebarFormValues = SidebarModulesAdminConfig

const toTitleCase = (value: string) =>
  value
    .replaceAll(/[_-]+/g, ' ')
    .replaceAll(/\b\w/g, (char) => char.toUpperCase())

export function SidebarModulesSection({
  config,
  initialSerialized,
  initialTags,
  initialTagsSerialized,
  initialTagColor,
}: SidebarModulesSectionProps) {
  const { t, i18n } = useTranslation()
  const updateOptionsBulk = useUpdateOptionsBulk()
  const [moduleTags, setModuleTags] =
    useState<SidebarModuleTagsConfig>(initialTags)
  const [tagColor, setTagColor] = useState<string>(() =>
    normalizeSidebarTagColor(initialTagColor)
  )
  const [selectedTagLang, setSelectedTagLang] = useState<string>(() =>
    normalizeSidebarTagLang(i18n.language)
  )

  const sectionMeta: Record<string, { title: string; description: string }> = {
    chat: {
      title: t('Chat area'),
      description: t('Playground experiments and live conversations.'),
    },
    console: {
      title: t('Console area'),
      description: t('Dashboards, tokens, and usage analytics.'),
    },
    personal: {
      title: t('Personal area'),
      description: t('Wallet management and personal preferences.'),
    },
    admin: {
      title: t('Admin area'),
      description: t('Global configuration and administrative tools.'),
    },
  }

  const moduleMeta: Record<
    string,
    Record<string, { title: string; description: string }>
  > = {
    chat: {
      playground: {
        title: t('Playground'),
        description: t('Experiment with prompts and models in real time.'),
      },
      studio: {
        title: t('Studio'),
        description: t(
          'Create images and videos with the configured media models.'
        ),
      },
      chat: {
        title: t('Chat'),
        description: t('Access previous conversations and start new ones.'),
      },
    },
    console: {
      detail: {
        title: t('Dashboard'),
        description: t('Aggregated usage metrics and trend charts.'),
      },
      token: {
        title: t('Token management'),
        description: t('Create, revoke, and audit API tokens.'),
      },
      custom_models: {
        title: t('Custom Models'),
        description: t('Manage fine-tuned models and private auto model aliases.'),
      },
      log: {
        title: t('Usage logs'),
        description: t('Detailed request logs for investigations.'),
      },
      midjourney: {
        title: t('Drawing logs'),
        description: t('History of MjProxy-style image tasks.'),
      },
      task: {
        title: t('Task logs'),
        description: t('Background job tracker for queued work.'),
      },
    },
    personal: {
      topup: {
        title: t('Wallet'),
        description: t('Top up balance and view billing history.'),
      },
      personal: {
        title: t('Profile'),
        description: t('Personal settings and profile management.'),
      },
      ticket: {
        title: t('Support Tickets'),
        description: t('Open a support request and talk to the administrators.'),
      },
      byog: {
        title: t('BYOG'),
        description: t('Run your own worker with your hardware and earn.'),
      },
    },
    admin: {
      channel: {
        title: t('Channels'),
        description: t('Configure upstream providers and routing.'),
      },
      models: {
        title: t('Models'),
        description: t('Manage catalog visibility and pricing.'),
      },
      proxy_pool: {
        title: t('Proxy Pool'),
        description: t('Assign managed proxies to each key of multi-key channels.'),
      },
      redemption: {
        title: t('Redeem codes'),
        description: t('Create and review invite or credit codes.'),
      },
      user: {
        title: t('Users'),
        description: t('Administer user accounts and roles.'),
      },
      reseller: {
        title: t('Reseller'),
        description: t('Reseller program for bulk account onboarding.'),
      },
      system_info: {
        title: t('System Info'),
        description: t('Runtime and build information for the platform.'),
      },
      setting: {
        title: t('System settings'),
        description: t('Advanced platform configuration.'),
      },
      subscription: {
        title: t('Subscription Management'),
        description: t('Manage subscription plans and pricing.'),
      },
      byog: {
        title: t('BYOG Management'),
        description: t('Run and moderate the bring-your-own-GPU network.'),
      },
      blog: {
        title: t('Blog Management'),
        description: t('Write and publish posts of the blog.'),
      },
      statistics: {
        title: t('Statistics'),
        description: t('Site-wide usage statistics and reports.'),
      },
      ticket: {
        title: t('Ticket Management'),
        description: t('Manage the tickets users send you, in one place.'),
      },
    },
  }
  const formDefaults = useMemo(() => config, [config])

  const form = useForm<SidebarFormValues>({
    defaultValues: formDefaults,
  })

  useEffect(() => {
    form.reset(formDefaults)
  }, [formDefaults, form])

  useEffect(() => {
    setModuleTags(initialTags)
  }, [initialTags])

  useEffect(() => {
    setTagColor(normalizeSidebarTagColor(initialTagColor))
  }, [initialTagColor])

  const onSubmit = async (values: SidebarFormValues) => {
    const serialized = serializeSidebarModulesAdmin(values)
    const serializedTags = serializeSidebarModuleTags(moduleTags)
    const normalizedColor = normalizeSidebarTagColor(tagColor)
    const payload: Record<string, string> = {}

    if (serialized !== initialSerialized) {
      payload.SidebarModulesAdmin = serialized
    }
    if (serializedTags !== initialTagsSerialized) {
      payload.SidebarModuleTags = serializedTags
    }
    if (normalizedColor !== normalizeSidebarTagColor(initialTagColor)) {
      payload.SidebarModuleTagColor = normalizedColor
    }
    if (Object.keys(payload).length === 0) {
      return
    }

    try {
      await updateOptionsBulk.mutateAsync(payload)
      toast.success(t('Setting updated successfully'))
    } catch (error) {
      toast.error(
        error instanceof Error
          ? error.message
          : t('Failed to update setting')
      )
    }
  }

  const resetToDefault = () => {
    form.reset(SIDEBAR_MODULES_DEFAULT)
    setModuleTags({})
    setTagColor(DEFAULT_SIDEBAR_TAG_COLOR)
  }

  const sections = Object.entries(config)
  const activeTagColor = normalizeSidebarTagColor(tagColor)

  return (
    <SettingsSection title={t('Sidebar modules')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            onReset={resetToDefault}
            isSaving={updateOptionsBulk.isPending}
            resetLabel='Reset to default'
            saveLabel='Save sidebar modules'
          />

          <div
            data-settings-form-span='full'
            className='bg-card rounded-xl border p-4 shadow-xs'
          >
            <div className='flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between'>
              <div className='space-y-1'>
                <div className='flex items-center gap-2'>
                  <Palette className='text-primary size-4' />
                  <Label className='text-sm font-semibold'>
                    {t('Sidebar Tag Color')}
                  </Label>
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Choose the accent color for optional right-aligned module tags displayed on sidebar buttons.'
                  )}
                </p>
              </div>
              <div className='bg-muted/40 inline-flex shrink-0 items-center gap-2.5 rounded-lg border px-3 py-1.5 text-xs font-medium'>
                <span>{t('Playground')}</span>
                <span
                  className='inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] leading-tight font-semibold tracking-tight'
                  style={{
                    backgroundColor: `${activeTagColor}1a`,
                    borderColor: `${activeTagColor}4d`,
                    color: activeTagColor,
                  }}
                >
                  {t('Free')}
                </span>
              </div>
            </div>

            <div className='mt-3 flex flex-wrap items-center justify-between gap-3 border-t pt-3'>
              <div className='flex flex-wrap items-center gap-2'>
                {SIDEBAR_TAG_COLOR_PRESETS.map((preset) => {
                  const isSelected = activeTagColor === preset.value
                  return (
                    <button
                      key={preset.value}
                      type='button'
                      onClick={() => setTagColor(preset.value)}
                      title={preset.label}
                      aria-label={preset.label}
                      aria-pressed={isSelected}
                      className={`flex size-7 items-center justify-center rounded-full border-2 transition-transform hover:scale-105 ${
                        isSelected
                          ? 'border-foreground ring-ring/40 ring-2'
                          : 'border-transparent'
                      }`}
                      style={{ backgroundColor: preset.value }}
                    />
                  )
                })}
                <label className='bg-background hover:bg-muted/50 ml-1 inline-flex cursor-pointer items-center gap-2 rounded-md border px-2.5 py-1 text-xs font-medium'>
                  <input
                    type='color'
                    value={activeTagColor}
                    onChange={(e) => setTagColor(e.target.value)}
                    className='size-4 cursor-pointer rounded border-0 bg-transparent p-0'
                    aria-label={t('Custom color')}
                  />
                  <span className='font-mono uppercase'>{activeTagColor}</span>
                </label>
              </div>

              <div className='flex flex-wrap items-center gap-1.5'>
                <span className='text-muted-foreground text-xs font-medium'>
                  {t('Tag language')}:
                </span>
                {SIDEBAR_TAG_LANGUAGES.map((lang) => (
                  <button
                    key={lang.code}
                    type='button'
                    onClick={() => setSelectedTagLang(lang.code)}
                    className={`rounded-md border px-2 py-1 text-xs font-medium transition-colors ${
                      selectedTagLang === lang.code
                        ? 'border-primary bg-primary text-primary-foreground'
                        : 'border-border bg-background hover:bg-muted text-muted-foreground'
                    }`}
                  >
                    {lang.label}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {sections.map(([sectionKey, sectionConfig]) => {
            const sectionInfo = sectionMeta[sectionKey] ?? {
              title: toTitleCase(sectionKey),
              description: t('Custom sidebar section'),
            }
            const modules = Object.entries(sectionConfig).filter(
              ([moduleKey]) => moduleKey !== 'enabled'
            )

            return (
              <SettingsControlGroup key={sectionKey}>
                <FormField
                  control={form.control}
                  // eslint-disable-next-line @typescript-eslint/no-explicit-any
                  name={`${sectionKey}.enabled` as any}
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{sectionInfo.title}</FormLabel>
                        <FormDescription>
                          {sectionInfo.description}
                        </FormDescription>
                      </SettingsSwitchContent>
                      <FormControl>
                        <Switch
                          checked={Boolean(field.value)}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </SettingsSwitchItem>
                  )}
                />

                <SettingsControlChildren className='grid gap-3 md:grid-cols-2'>
                  {modules.map(([moduleKey]) => {
                    const moduleInfo = moduleMeta[sectionKey]?.[moduleKey] ?? {
                      title: toTitleCase(moduleKey),
                      description: t('Custom module'),
                    }
                    const tagFieldKey = `${sectionKey}.${moduleKey}`
                    const tagValue = getSidebarModuleTagForLang(
                      moduleTags,
                      tagFieldKey,
                      selectedTagLang
                    )
                    return (
                      <FormField
                        key={tagFieldKey}
                        control={form.control}
                        // eslint-disable-next-line @typescript-eslint/no-explicit-any
                        name={tagFieldKey as any}
                        render={({ field }) => {
                          const sectionEnabled = Boolean(
                            // eslint-disable-next-line @typescript-eslint/no-explicit-any
                            form.watch(`${sectionKey}.enabled` as any)
                          )
                          const isModuleActive =
                            sectionEnabled && Boolean(field.value)
                          return (
                            <div className='bg-card/50 flex flex-col gap-2.5 rounded-lg border px-3.5 py-3'>
                              <SettingsSwitchItem className='py-0'>
                                <SettingsSwitchContent>
                                  <div className='flex items-center gap-2'>
                                    <FormLabel>{moduleInfo.title}</FormLabel>
                                    {tagValue.trim() && (
                                      <span
                                        className='inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] leading-tight font-semibold tracking-tight'
                                        style={{
                                          backgroundColor: `${activeTagColor}1a`,
                                          borderColor: `${activeTagColor}4d`,
                                          color: activeTagColor,
                                        }}
                                      >
                                        {tagValue.trim()}
                                      </span>
                                    )}
                                  </div>
                                  <FormDescription>
                                    {moduleInfo.description}
                                  </FormDescription>
                                </SettingsSwitchContent>
                                <FormControl>
                                  <Switch
                                    checked={Boolean(field.value)}
                                    onCheckedChange={field.onChange}
                                    disabled={!sectionEnabled}
                                  />
                                </FormControl>
                              </SettingsSwitchItem>
                              <div className='flex items-center gap-2 border-t pt-2'>
                                <Tag className='text-muted-foreground size-3.5 shrink-0' />
                                <Input
                                  value={tagValue}
                                  onChange={(e) => {
                                    setModuleTags((prev) =>
                                      setSidebarModuleTagForLang(
                                        prev,
                                        tagFieldKey,
                                        selectedTagLang,
                                        e.target.value
                                      )
                                    )
                                  }}
                                  maxLength={24}
                                  disabled={!isModuleActive}
                                  placeholder={t(
                                    'Optional tag (e.g. Free, Beta, New)'
                                  )}
                                  className='h-8 text-xs'
                                  aria-label={`${moduleInfo.title} ${t('Tag')} (${selectedTagLang})`}
                                />
                              </div>
                            </div>
                          )
                        }}
                      />
                    )
                  })}
                </SettingsControlChildren>
              </SettingsControlGroup>
            )
          })}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
