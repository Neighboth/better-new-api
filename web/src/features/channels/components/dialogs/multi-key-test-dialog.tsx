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
import { useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  KeyRound,
  Loader2,
  RefreshCw,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { cn } from '@/lib/utils'

import { deleteMultiKeys, testAllKeysOfChannel } from '../../api'
import { channelsQueryKeys } from '../../lib'
import type { KeyTestOutcome } from '../../types'
import { useChannels } from '../channels-provider'

type MultiKeyTestDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function MultiKeyTestDialog({
  open,
  onOpenChange,
}: MultiKeyTestDialogProps) {
  const { t } = useTranslation()
  const { currentRow } = useChannels()
  const queryClient = useQueryClient()

  const [isLoading, setIsLoading] = useState(false)
  const [results, setResults] = useState<KeyTestOutcome[]>([])
  const [selectedIndices, setSelectedIndices] = useState<Set<number>>(new Set())
  const [confirmDeleteType, setConfirmDeleteType] = useState<
    'failed' | 'selected' | null
  >(null)
  const [isDeleting, setIsDeleting] = useState(false)

  const runTests = useCallback(async () => {
    if (!currentRow?.id) return
    setIsLoading(true)
    setSelectedIndices(new Set())
    try {
      const res = await testAllKeysOfChannel(currentRow.id)
      if (res.success && Array.isArray(res.data)) {
        setResults(res.data)
      } else {
        toast.error(res.message || t('Failed to test keys'))
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t('Failed to test keys'))
    } finally {
      setIsLoading(false)
    }
  }, [currentRow?.id, t])

  useEffect(() => {
    if (open && currentRow) {
      void runTests()
    } else {
      setResults([])
      setSelectedIndices(new Set())
    }
  }, [open, currentRow, runTests])

  const workingCount = useMemo(
    () => results.filter((r) => r.status === 'success').length,
    [results]
  )
  const failingCount = useMemo(
    () => results.filter((r) => r.status === 'error').length,
    [results]
  )
  const failedIndices = useMemo(
    () => results.filter((r) => r.status === 'error').map((r) => r.index),
    [results]
  )

  const allSelected = useMemo(
    () => results.length > 0 && selectedIndices.size === results.length,
    [results.length, selectedIndices.size]
  )

  const toggleSelectAll = () => {
    if (allSelected) {
      setSelectedIndices(new Set())
    } else {
      setSelectedIndices(new Set(results.map((r) => r.index)))
    }
  }

  const toggleSelectKey = (index: number) => {
    const next = new Set(selectedIndices)
    if (next.has(index)) {
      next.delete(index)
    } else {
      next.add(index)
    }
    setSelectedIndices(next)
  }

  const handleDelete = async () => {
    if (!currentRow?.id || !confirmDeleteType) return
    const indicesToDelete =
      confirmDeleteType === 'failed' ? failedIndices : [...selectedIndices]

    if (indicesToDelete.length === 0) {
      setConfirmDeleteType(null)
      return
    }

    setIsDeleting(true)
    try {
      const res = await deleteMultiKeys(currentRow.id, indicesToDelete)
      if (res.success) {
        toast.success(res.message || t('Keys deleted successfully'))
        queryClient.invalidateQueries({ queryKey: channelsQueryKeys.lists() })
        setConfirmDeleteType(null)
        // Refresh tests after deletion
        void runTests()
      } else {
        toast.error(res.message || t('Failed to delete keys'))
      }
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : t('Failed to delete keys')
      )
    } finally {
      setIsDeleting(false)
    }
  }

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={onOpenChange}
        title={
          <div className='flex items-center gap-2'>
            <span>{t('Test Channel Keys')}</span>
            {currentRow && (
              <span className='text-muted-foreground max-w-[280px] truncate text-sm font-normal'>
                - {currentRow.name}
              </span>
            )}
          </div>
        }
        description={t(
          'Runs a parallel connectivity test for every key in this multi-key channel to detect dead or expired keys.'
        )}
        contentClassName='max-w-3xl sm:max-w-3xl max-h-[90vh] flex flex-col p-6'
      >
        <div className='flex min-h-0 flex-1 flex-col gap-4 py-2'>
          {/* Summary Stats */}
          <div className='grid grid-cols-3 gap-3'>
            <div className='border-border/80 bg-card/60 flex flex-col gap-0.5 rounded-xl border p-3'>
              <span className='text-muted-foreground text-[11px] font-medium'>
                {t('Total Keys')}
              </span>
              <span className='text-xl font-bold'>{results.length}</span>
            </div>

            <div className='flex flex-col gap-0.5 rounded-xl border border-emerald-500/20 bg-emerald-500/5 p-3'>
              <div className='flex items-center gap-1.5 text-emerald-600 dark:text-emerald-400'>
                <CheckCircle2 className='size-3.5' />
                <span className='text-[11px] font-medium'>{t('Working')}</span>
              </div>
              <span className='text-xl font-bold text-emerald-600 dark:text-emerald-400'>
                {workingCount}
              </span>
            </div>

            <div className='border-destructive/20 bg-destructive/5 flex flex-col gap-0.5 rounded-xl border p-3'>
              <div className='text-destructive flex items-center gap-1.5'>
                <XCircle className='size-3.5' />
                <span className='text-[11px] font-medium'>{t('Failed')}</span>
              </div>
              <span className='text-destructive text-xl font-bold'>
                {failingCount}
              </span>
            </div>
          </div>

          {/* Action Toolbar */}
          <div className='border-border/60 flex items-center justify-between gap-2 border-b pb-2.5'>
            <div className='flex items-center gap-2'>
              <Checkbox
                checked={allSelected}
                onCheckedChange={toggleSelectAll}
                disabled={isLoading || results.length === 0}
                id='select-all-keys'
              />
              <label
                htmlFor='select-all-keys'
                className='text-muted-foreground cursor-pointer text-xs font-medium select-none'
              >
                {t('Select All')}
                {selectedIndices.size > 0 && ` (${selectedIndices.size})`}
              </label>
            </div>

            <div className='flex items-center gap-2'>
              <Button
                variant='outline'
                size='sm'
                onClick={() => void runTests()}
                disabled={isLoading}
                className='h-8 gap-1.5 text-xs'
              >
                <RefreshCw
                  className={cn('size-3.5', isLoading && 'animate-spin')}
                />
                {t('Retest All')}
              </Button>

              {failingCount > 0 && (
                <Button
                  variant='destructive'
                  size='sm'
                  onClick={() => setConfirmDeleteType('failed')}
                  disabled={isLoading || isDeleting}
                  className='h-8 gap-1.5 text-xs'
                >
                  <Trash2 className='size-3.5' />
                  {t('Delete All Failed ({{count}})', { count: failingCount })}
                </Button>
              )}

              {selectedIndices.size > 0 && (
                <Button
                  variant='outline'
                  size='sm'
                  onClick={() => setConfirmDeleteType('selected')}
                  disabled={isLoading || isDeleting}
                  className='text-destructive border-destructive/40 hover:bg-destructive/10 h-8 gap-1.5 text-xs'
                >
                  <Trash2 className='size-3.5' />
                  {t('Delete Selected ({{count}})', {
                    count: selectedIndices.size,
                  })}
                </Button>
              )}
            </div>
          </div>

          {/* Results List */}
          <div className='border-border/70 bg-background/50 flex max-h-[460px] min-h-[300px] flex-1 flex-col overflow-hidden rounded-xl border'>
            {isLoading && (
              <div className='text-muted-foreground flex flex-1 flex-col items-center justify-center gap-3 p-8'>
                <Loader2 className='text-primary size-8 animate-spin' />
                <p className='text-xs font-medium'>
                  {t('Testing keys in parallel...')}
                </p>
              </div>
            )}
            {!isLoading && results.length === 0 && (
              <div className='text-muted-foreground flex flex-1 flex-col items-center justify-center gap-2 p-8 text-center'>
                <KeyRound className='size-8 opacity-30' />
                <p className='text-xs'>{t('No keys found in this channel.')}</p>
              </div>
            )}
            {!isLoading && results.length > 0 && (
              <div className='divide-border/50 flex-1 divide-y overflow-y-auto'>
                {results.map((item) => {
                  const isSuccess = item.status === 'success'
                  const isChecked = selectedIndices.has(item.index)
                  return (
                    <div
                      key={item.index}
                      onClick={() => toggleSelectKey(item.index)}
                      className={cn(
                        'p-3 flex items-start gap-3 hover:bg-muted/40 transition-colors cursor-pointer text-xs',
                        isChecked && 'bg-primary/5',
                        !isSuccess && 'bg-destructive/[0.02]'
                      )}
                    >
                      <Checkbox
                        checked={isChecked}
                        onCheckedChange={() => toggleSelectKey(item.index)}
                        onClick={(e) => e.stopPropagation()}
                        className='mt-0.5'
                      />

                      <span className='text-muted-foreground min-w-[28px] font-mono text-[11px] font-semibold'>
                        #{item.index + 1}
                      </span>

                      <div className='min-w-0 flex-1 space-y-1'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <span className='max-w-[360px] truncate font-mono text-[12px] font-medium'>
                            {item.key}
                          </span>

                          {isSuccess ? (
                            <span className='inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-600 dark:text-emerald-400'>
                              <CheckCircle2 className='size-3' />
                              {t('Working')}
                            </span>
                          ) : (
                            <span className='bg-destructive/10 text-destructive inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-[10px] font-medium'>
                              <XCircle className='size-3' />
                              {t('Failed')}
                            </span>
                          )}

                          {item.latency_ms > 0 && (
                            <span className='text-muted-foreground py-0.2 bg-muted/60 rounded px-1.5 font-mono text-[10px]'>
                              {item.latency_ms} ms
                            </span>
                          )}
                        </div>

                        {!isSuccess && item.error && (
                          <p className='text-destructive/90 bg-destructive/5 border-destructive/20 rounded-md border p-1.5 font-mono text-[11px] break-words'>
                            {item.error}
                          </p>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </Dialog>

      {/* Confirmation Dialog for Deletions */}
      <ConfirmDialog
        open={confirmDeleteType !== null}
        onOpenChange={(open) => !open && setConfirmDeleteType(null)}
        destructive
        isLoading={isDeleting}
        title={
          <div className='text-destructive flex items-center gap-2'>
            <AlertTriangle className='size-5' />
            <span>{t('Confirm Key Deletion')}</span>
          </div>
        }
        desc={
          confirmDeleteType === 'failed'
            ? t(
                'Are you sure you want to permanently delete all {{count}} failing key(s) from this channel? This action cannot be undone.',
                { count: failedIndices.length }
              )
            : t(
                'Are you sure you want to permanently delete {{count}} selected key(s) from this channel? This action cannot be undone.',
                { count: selectedIndices.size }
              )
        }
        handleConfirm={handleDelete}
      />
    </>
  )
}
