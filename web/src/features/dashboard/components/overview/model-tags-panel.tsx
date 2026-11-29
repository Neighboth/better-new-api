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
import { Check, Copy, Tags } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { IconBadge } from '@/components/ui/icon-badge'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { useStatus } from '@/hooks/use-status'
import {
  BUILTIN_MODEL_TAGS,
  parseModelTagsConfig,
  resolveLocalizedText,
} from '@/lib/console-content-config'

interface DisplayTag {
  id: string
  tag: string
  description: string
}

export function ModelTagsPanel() {
  const { t, i18n } = useTranslation()
  const { status } = useStatus()
  const { copyToClipboard } = useCopyToClipboard()
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const visibleTags = useMemo<DisplayTag[]>(() => {
    if (status?.model_tags_box_enabled === false) {
      return []
    }
    const config = parseModelTagsConfig(
      typeof status?.model_tags_config === 'string'
        ? status.model_tags_config
        : ''
    )
    const disabledSet = new Set(
      config.disabled_builtins.map((item) => item.toLowerCase())
    )
    const webSearchEnabled = Boolean(status?.web_search_enabled)
    const result: DisplayTag[] = []

    for (const builtin of BUILTIN_MODEL_TAGS) {
      if (builtin.requiresWebSearch && !webSearchEnabled) continue
      if (disabledSet.has(builtin.tag.toLowerCase())) continue
      const customDesc = resolveLocalizedText(
        config.builtin_descriptions_i18n[builtin.tag],
        config.builtin_descriptions[builtin.tag] ?? '',
        i18n.language
      )
      result.push({
        id: `builtin-${builtin.tag}`,
        tag: builtin.tag,
        description: customDesc || t(builtin.defaultDescriptionKey),
      })
    }

    for (const custom of config.custom_tags) {
      if (!custom.enabled) continue
      result.push({
        id: custom.id,
        tag: custom.tag,
        description: resolveLocalizedText(
          custom.descriptions_i18n,
          custom.description,
          i18n.language
        ),
      })
    }

    return result
  }, [
    i18n.language,
    status?.model_tags_box_enabled,
    status?.model_tags_config,
    status?.web_search_enabled,
    t,
  ])

  if (visibleTags.length === 0) {
    return null
  }

  const handleCopyTag = async (item: DisplayTag) => {
    const ok = await copyToClipboard(item.tag)
    if (ok) {
      toast.success(t('Copied tag {{tag}}', { tag: item.tag }))
      setCopiedId(item.id)
      window.setTimeout(() => {
        setCopiedId((prev) => (prev === item.id ? null : prev))
      }, 1500)
    }
  }

  return (
    <section className='bg-card overflow-hidden rounded-2xl border border-red-500/20 shadow-xs'>
      <div className='flex items-center gap-2 border-b border-red-500/15 bg-red-500/[0.03] px-4 py-3 sm:px-5'>
        <IconBadge
          tone='destructive'
          size='sm'
          className='bg-red-500/15 text-red-600 dark:bg-red-500/20 dark:text-red-400'
        >
          <Tags />
        </IconBadge>
        <h3 className='text-sm font-semibold'>{t('Model suffix tags')}</h3>
        <span className='text-muted-foreground ml-auto text-xs'>
          {t('Append to any model ID in API requests')}
        </span>
      </div>

      <div className='grid grid-cols-1 gap-2 p-4 sm:grid-cols-2 sm:p-5 lg:grid-cols-3'>
        {visibleTags.map((item) => {
          const isCopied = copiedId === item.id
          return (
            <button
              key={item.id}
              type='button'
              onClick={() => handleCopyTag(item)}
              className='bg-muted/35 hover:bg-muted/60 group flex cursor-pointer items-start justify-between gap-2.5 rounded-xl border border-border/60 px-3 py-2.5 text-left transition-colors'
            >
              <div className='min-w-0 flex-1'>
                <span className='inline-block rounded-md bg-red-600 px-2 py-0.5 font-mono text-xs font-semibold text-white shadow-xs dark:bg-red-500 dark:text-white'>
                  {item.tag}
                </span>
                {item.description && (
                  <p className='text-muted-foreground mt-1.5 text-xs leading-relaxed'>
                    {item.description}
                  </p>
                )}
              </div>
              <span className='text-muted-foreground group-hover:text-foreground mt-0.5 shrink-0 transition-colors'>
                {isCopied ? (
                  <Check className='text-success size-3.5' />
                ) : (
                  <Copy className='size-3.5' />
                )}
              </span>
            </button>
          )
        })}
      </div>
    </section>
  )
}
