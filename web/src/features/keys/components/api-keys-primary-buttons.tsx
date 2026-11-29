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
import { Check, ChevronDown, Copy, Globe, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useApiInfo } from '@/features/dashboard/hooks/use-status-data'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { useStatus } from '@/hooks/use-status'

import { useApiKeys } from './api-keys-provider'

interface AddressEntry {
  key: string
  label: string
  url: string
  description?: string
}

export function ApiKeysPrimaryButtons() {
  const { t } = useTranslation()
  const { setOpen } = useApiKeys()
  const { status } = useStatus()
  const { items: apiInfoItems } = useApiInfo()
  const { copyToClipboard } = useCopyToClipboard()
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  const addresses = useMemo<AddressEntry[]>(() => {
    const entries: AddressEntry[] = []
    const seen = new Set<string>()

    const rawDefault =
      (typeof status?.server_address === 'string' &&
        status.server_address.trim()) ||
      (typeof window !== 'undefined' ? window.location.origin : '')

    if (rawDefault) {
      const stripped = rawDefault.replace(/\/+$/, '')
      const normalized = /\/v1$/i.test(stripped) ? stripped : `${stripped}/v1`
      seen.add(normalized.toLowerCase())
      entries.push({
        key: 'default',
        label: t('Default API address'),
        url: normalized,
      })
    }

    apiInfoItems.forEach((item, index) => {
      const url = item.url?.trim().replace(/\/+$/, '')
      if (!url || seen.has(url.toLowerCase())) return
      seen.add(url.toLowerCase())
      entries.push({
        key: `api-info-${index}`,
        label: item.route?.trim() || t('API Address'),
        url,
        description: item.description?.trim() || undefined,
      })
    })

    return entries
  }, [apiInfoItems, status?.server_address, t])

  const handleCopy = async (entry: AddressEntry) => {
    const ok = await copyToClipboard(entry.url)
    if (ok) {
      toast.success(t('API address copied'))
      setCopiedKey(entry.key)
      window.setTimeout(() => {
        setCopiedKey((current) => (current === entry.key ? null : current))
      }, 1500)
    }
  }

  return (
    <div className='flex flex-wrap items-center gap-2'>
      {addresses.length > 0 && (
        <Popover>
          <PopoverTrigger
            render={
              <Button
                type='button'
                variant='outline'
                size='sm'
                className='rounded-full px-3.5'
              />
            }
          >
            <Globe className='h-4 w-4' />
            <span>{t('API Addresses')}</span>
            <ChevronDown className='h-3.5 w-3.5 opacity-70' />
          </PopoverTrigger>
          <PopoverContent
            align='end'
            sideOffset={8}
            className='w-80 rounded-xl p-3.5 sm:w-96'
          >
            <div className='mb-2.5 text-sm font-semibold'>
              {t('API Addresses')}
            </div>
            <div className='max-h-72 space-y-2 overflow-y-auto'>
              {addresses.map((entry) => {
                const isCopied = copiedKey === entry.key
                return (
                  <div
                    key={entry.key}
                    className='bg-muted/45 flex items-center justify-between gap-2.5 rounded-xl border px-3 py-2.5'
                  >
                    <div className='min-w-0 flex-1'>
                      <div className='truncate text-sm font-medium'>
                        {entry.label}
                      </div>
                      <div className='text-muted-foreground truncate font-mono text-xs'>
                        {entry.url}
                      </div>
                      {entry.description && (
                        <div className='text-muted-foreground mt-0.5 truncate text-[11px]'>
                          {entry.description}
                        </div>
                      )}
                    </div>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon'
                      className='size-8 shrink-0'
                      onClick={() => handleCopy(entry)}
                      aria-label={t('Copy')}
                    >
                      {isCopied ? (
                        <Check className='text-success size-4' />
                      ) : (
                        <Copy className='size-4' />
                      )}
                    </Button>
                  </div>
                )
              })}
            </div>
          </PopoverContent>
        </Popover>
      )}
      <Button size='sm' onClick={() => setOpen('create')}>
        <Plus className='h-4 w-4' />
        {t('Create API Key')}
      </Button>
    </div>
  )
}
