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
import { Plus, Search } from 'lucide-react'
import { useState, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { safeJsonParseWithValidation } from '../utils/json-parser'
import { isObjectRecord } from '../utils/json-validators'
import { RateLimitDialog, type RateLimitEntryData } from './rate-limit-dialog'

type RateLimitVisualEditorProps = {
  value: string
  onChange: (value: string) => void
  concurrencyValue?: string
  onConcurrencyChange?: (value: string) => void
}

type RateLimitEntry = RateLimitEntryData

export function RateLimitVisualEditor({
  value,
  onChange,
  concurrencyValue = '{}',
  onConcurrencyChange,
}: RateLimitVisualEditorProps) {
  const { t } = useTranslation()
  const [searchText, setSearchText] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editData, setEditData] = useState<RateLimitEntry | null>(null)

  const rateLimits = useMemo(() => {
    const parsed = safeJsonParseWithValidation<Record<string, unknown>>(value, {
      fallback: {},
      validator: isObjectRecord,
      validatorMessage: 'Rate limits must be a JSON object',
      context: 'rate limits',
    })

    const concurrency = safeJsonParseWithValidation<Record<string, unknown>>(
      concurrencyValue,
      { fallback: {}, validator: isObjectRecord, silent: true }
    )
    const groups = new Set([
      ...Object.keys(parsed),
      ...Object.keys(concurrency),
    ])
    return [...groups]
      .map((group) => [group, parsed[group] ?? [0, 2147483647]] as const)
      .map(([groupName, limits]): RateLimitEntry | null => {
        if (
          Array.isArray(limits) &&
          limits.length === 2 &&
          typeof limits[0] === 'number' &&
          typeof limits[1] === 'number'
        ) {
          return {
            groupName,
            inheritRateLimit: !Object.hasOwn(parsed, groupName),
            maxRequests: limits[0],
            maxSuccess: limits[1],
            concurrency:
              typeof concurrency[groupName] === 'number' &&
              Number.isSafeInteger(concurrency[groupName]) &&
              concurrency[groupName] >= 0
                ? concurrency[groupName]
                : undefined,
          }
        }
        return null
      })
      .filter((item): item is RateLimitEntry => item !== null)
  }, [value, concurrencyValue])

  const filteredRateLimits = useMemo(() => {
    if (!searchText) return rateLimits
    const lowerSearch = searchText.toLowerCase()
    return rateLimits.filter((limit) =>
      limit.groupName.toLowerCase().includes(lowerSearch)
    )
  }, [rateLimits, searchText])

  const handleSave = (data: RateLimitEntryData) => {
    const parsed = safeJsonParseWithValidation<Record<string, unknown>>(value, {
      fallback: {},
      validator: isObjectRecord,
      silent: true,
    })

    if (editData && editData.groupName !== data.groupName) {
      delete parsed[editData.groupName]
    }

    if (data.inheritRateLimit) delete parsed[data.groupName]
    else parsed[data.groupName] = [data.maxRequests, data.maxSuccess]

    onChange(JSON.stringify(parsed, null, 2))
    const concurrency = safeJsonParseWithValidation<Record<string, unknown>>(
      concurrencyValue,
      { fallback: {}, validator: isObjectRecord, silent: true }
    )
    if (editData && editData.groupName !== data.groupName) {
      delete concurrency[editData.groupName]
    }
    if (data.concurrency === undefined) delete concurrency[data.groupName]
    else concurrency[data.groupName] = data.concurrency
    onConcurrencyChange?.(JSON.stringify(concurrency))
  }

  const handleDelete = (groupName: string) => {
    const parsed = safeJsonParseWithValidation<Record<string, unknown>>(value, {
      fallback: {},
      validator: isObjectRecord,
      silent: true,
    })

    delete parsed[groupName]
    const concurrency = safeJsonParseWithValidation<Record<string, unknown>>(
      concurrencyValue,
      { fallback: {}, validator: isObjectRecord, silent: true }
    )
    delete concurrency[groupName]
    onConcurrencyChange?.(JSON.stringify(concurrency))

    onChange(JSON.stringify(parsed, null, 2))
  }

  const handleEdit = (limit: RateLimitEntry) => {
    setEditData(limit)
    setDialogOpen(true)
  }

  const handleAdd = () => {
    setEditData(null)
    setDialogOpen(true)
  }

  return (
    <div className='space-y-4'>
      <div className='flex items-center gap-4'>
        <div className='relative flex-1'>
          <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
          <Input
            placeholder={t('Search group names...')}
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
            className='pl-9'
          />
        </div>
        <Button onClick={handleAdd}>
          <Plus className='mr-2 h-4 w-4' />
          {t('Add group')}
        </Button>
      </div>

      <StaticDataTable
        data={filteredRateLimits}
        getRowKey={(limit) => limit.groupName}
        emptyContent={
          searchText
            ? t('No groups match your search')
            : t(
                'No group-based rate limits configured. Click "Add group" to get started.'
              )
        }
        columns={[
          {
            id: 'group',
            header: t('Group Name'),
            cellClassName: 'font-medium',
            cell: (limit) => limit.groupName,
          },
          {
            id: 'max-requests',
            header: t('Max Requests (incl. failures)'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (limit) => {
              let label = limit.maxRequests.toLocaleString()
              if (limit.inheritRateLimit) label = t('Default')
              else if (limit.maxRequests === 0) label = t('Unlimited')
              return <span className='font-mono'>{label}</span>
            },
          },
          {
            id: 'max-success',
            header: t('Max Success'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (limit) => (
              <span className='font-mono'>
                {limit.inheritRateLimit
                  ? t('Default')
                  : limit.maxSuccess.toLocaleString()}
              </span>
            ),
          },
          {
            id: 'concurrency',
            header: t('Concurrency'),
            className: 'text-right',
            cellClassName: 'text-right tabular-nums',
            cell: (limit) => {
              if (limit.concurrency === undefined) return t('Default')
              if (limit.concurrency === 0) return t('Unlimited')
              return limit.concurrency.toLocaleString()
            },
          },
          {
            id: 'actions',
            header: t('Actions'),
            className: 'text-right',
            cellClassName: 'text-right',
            cell: (limit) => (
              <StaticRowActions
                editLabel={t('Edit')}
                deleteLabel={t('Delete')}
                menuLabel={t('Open menu')}
                onEdit={() => handleEdit(limit)}
                onDelete={() => handleDelete(limit.groupName)}
              />
            ),
          },
        ]}
      />

      <RateLimitDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        onSave={handleSave}
        editData={editData}
      />
    </div>
  )
}
