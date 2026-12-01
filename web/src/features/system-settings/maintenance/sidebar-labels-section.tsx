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
import { Languages } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  SIDEBAR_LABEL_LOCALES,
  type SidebarLabelLocale,
  type SidebarModuleLabelConfig,
} from '@/hooks/use-sidebar-config'

import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const LOCALE_NAMES: Record<SidebarLabelLocale, string> = {
  en: 'English',
  tr: 'Türkçe',
  fr: 'Français',
  ja: '日本語',
  ru: 'Русский',
  vi: 'Tiếng Việt',
  zh: '简体中文',
  'zh-TW': '繁體中文',
}

const PAGE_GROUPS: Array<{
  key: string
  group: string
  pages: Array<{ key: string; label: string }>
}> = [
  {
    key: 'chat',
    group: 'Chat',
    pages: [
      { key: 'chat.playground', label: 'Playground' },
      { key: 'chat.studio', label: 'Studio' },
      { key: 'chat.chat', label: 'Chat history' },
    ],
  },
  {
    key: 'console',
    group: 'Console',
    pages: [
      { key: 'console.detail', label: 'Dashboard' },
      { key: 'console.token', label: 'API Keys' },
      { key: 'console.custom_models', label: 'Custom Models' },
      { key: 'console.log', label: 'Usage Logs' },
      { key: 'console.midjourney', label: 'Drawing Logs' },
      { key: 'console.task', label: 'Task Logs' },
    ],
  },
  {
    key: 'personal',
    group: 'Personal',
    pages: [
      { key: 'personal.topup', label: 'Wallet' },
      { key: 'personal.personal', label: 'Profile' },
      { key: 'personal.ticket', label: 'Support Tickets' },
      { key: 'personal.byog', label: 'BYOG' },
    ],
  },
  {
    key: 'admin',
    group: 'Admin',
    pages: [
      { key: 'admin.channel', label: 'Channels' },
      { key: 'admin.models', label: 'Models' },
      { key: 'admin.proxy_pool', label: 'Proxy Pool' },
      { key: 'admin.redemption', label: 'Redemption Codes' },
      { key: 'admin.user', label: 'Users' },
      { key: 'admin.blog', label: 'Blog Management' },
      { key: 'admin.subscription', label: 'Subscriptions' },
      { key: 'admin.ticket', label: 'Ticket Management' },
      { key: 'admin.reseller', label: 'Reseller' },
      { key: 'admin.byog', label: 'BYOG Management' },
      { key: 'admin.statistics', label: 'Statistics' },
      { key: 'admin.system_info', label: 'System Info' },
      { key: 'admin.setting', label: 'System Settings' },
    ],
  },
]

const ALL_PAGES = PAGE_GROUPS.flatMap((group) =>
  group.pages.map((page) => ({ ...page, group: group.group }))
)

type SidebarLabelsSectionProps = {
  labels: SidebarModuleLabelConfig
  initialSerialized: string
}

export function SidebarLabelsSection({
  labels: initialLabels,
  initialSerialized,
}: SidebarLabelsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [labels, setLabels] = useState<SidebarModuleLabelConfig>(initialLabels)
  const [selectedKey, setSelectedKey] = useState(ALL_PAGES[0]?.key ?? '')
  const [draft, setDraft] = useState<Record<string, string>>({})

  useEffect(() => {
    setLabels(initialLabels)
  }, [initialLabels])

  useEffect(() => {
    const current = labels[selectedKey] ?? {}
    setDraft(
      Object.fromEntries(
        SIDEBAR_LABEL_LOCALES.map((locale) => [locale, current[locale] ?? ''])
      )
    )
  }, [labels, selectedKey])

  const selectedPage = useMemo(
    () => ALL_PAGES.find((page) => page.key === selectedKey),
    [selectedKey]
  )

  const saveLabels = async (next: SidebarModuleLabelConfig) => {
    const serialized = JSON.stringify(next)
    if (serialized === initialSerialized) return
    try {
      await updateOption.mutateAsync({
        key: 'SidebarModuleLabels',
        value: serialized,
      })
      setLabels(next)
      toast.success(t('Sidebar labels saved'))
    } catch {
      toast.error(t('Failed to save settings'))
    }
  }

  const handleSave = () => {
    const cleaned = Object.fromEntries(
      Object.entries(draft).filter(([, value]) => value.trim())
    ) as Partial<Record<SidebarLabelLocale, string>>
    const next = { ...labels }
    if (Object.keys(cleaned).length > 0) {
      next[selectedKey] = cleaned
    } else {
      delete next[selectedKey]
    }
    void saveLabels(next)
  }

  const handleReset = () => {
    const next = { ...labels }
    delete next[selectedKey]
    setDraft({})
    void saveLabels(next)
  }

  return (
    <SettingsSection
      title={t('Sidebar button labels')}
      description={t(
        'Override the sidebar button text for each page, with a separate label for every supported language. Leave a language empty to use the default translation.'
      )}
    >
      <SettingsPageFormActions
        onSave={handleSave}
        onReset={handleReset}
        isSaving={updateOption.isPending}
        resetLabel='Reset this page'
        saveLabel='Save sidebar labels'
      />
      <div className='space-y-4'>
        <div className='grid gap-3 sm:grid-cols-[minmax(0,280px)_1fr] sm:items-end'>
          <div className='space-y-1.5'>
            <Label>{t('Page')}</Label>
            <Select
              value={selectedKey}
              onValueChange={(value) => setSelectedKey(value ?? '')}
            >
              <SelectTrigger>
                <SelectValue>
                  {selectedPage
                    ? `${t(selectedPage.group)} / ${t(selectedPage.label)}`
                    : t('Select a page')}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {PAGE_GROUPS.map((group) => (
                  <SelectItem key={group.key} value={group.key} disabled>
                    {t(group.group)}
                  </SelectItem>
                ))}
                {ALL_PAGES.map((page) => (
                  <SelectItem key={page.key} value={page.key}>
                    {t(page.group)} / {t(page.label)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <p className='text-muted-foreground flex items-center gap-1.5 text-xs'>
            <Languages className='size-3.5' />
            {t(
              'The label is picked from the visitor’s active language and falls back to English.'
            )}
          </p>
        </div>

        <div className='grid gap-3 sm:grid-cols-2'>
          {SIDEBAR_LABEL_LOCALES.map((locale) => (
            <div key={locale} className='space-y-1'>
              <Label className='text-xs'>
                {LOCALE_NAMES[locale]}
                <span className='text-muted-foreground ml-1 font-mono text-[10px]'>
                  {locale}
                </span>
              </Label>
              <Input
                value={draft[locale] ?? ''}
                onChange={(event) =>
                  setDraft((current) => ({
                    ...current,
                    [locale]: event.target.value,
                  }))
                }
                placeholder={t(selectedPage?.label ?? 'Sidebar label')}
              />
            </div>
          ))}
        </div>

      </div>
    </SettingsSection>
  )
}
