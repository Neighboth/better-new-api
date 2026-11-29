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
} from '@/lib/console-content-config'

interface DisplayTag {
  id: string
  tag: string
  description: string
}

export function ModelTagsPanel() {
  const { t } = useTranslation()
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
      const customDesc = config.builtin_descriptions[builtin.tag]?.trim()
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
        description: custom.description,
      })
    }

    return result
  }, [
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
    <section className='bg-card overflow-hidden rounded-2xl border shadow-xs'>
      <div className='flex items-center gap-2 border-b px-4 py-3 sm:px-5'>
        <IconBadge tone='info' size='sm'>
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
              className='bg-muted/35 hover:bg-muted/60 group flex cursor-pointer items-start justify-between gap-2.5 rounded-xl border border-border/50 px-3 py-2.5 text-left transition-colors'
            >
              <div className='min-w-0 flex-1'>
                <span className='bg-primary/10 text-primary inline-block rounded-md px-1.5 py-0.5 font-mono text-xs font-semibold'>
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
