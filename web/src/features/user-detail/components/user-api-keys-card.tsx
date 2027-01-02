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
import { useMutation, useQuery } from '@tanstack/react-query'
import { KeyRound, Loader2, Pencil, Trash2, Eye, Plus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ApiKeysMutateDrawer } from '@/features/keys/components/api-keys-mutate-drawer'
import { ApiKeysProvider } from '@/features/keys/components/api-keys-provider'
import { api } from '@/lib/api'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  deleteUserDetailToken,
  getUserDetailTokens,
  type UserDetailToken,
} from '../api'

export function UserApiKeysCard({ userId }: { userId: number }) {
  const { t } = useTranslation()
  const [editTarget, setEditTarget] = useState<UserDetailToken | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<UserDetailToken | null>(null)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [revealed, setRevealed] = useState<Record<number, string>>({})

  useEffect(() => {
    setRevealed({})
    setEditTarget(null)
    setDrawerOpen(false)
  }, [userId])

  const tokensQuery = useQuery({
    queryKey: ['user-detail-tokens', userId],
    queryFn: async () => {
      const res = await getUserDetailTokens(userId)
      if (!res.success) {
        throw new Error(res.message || 'Failed to load API keys')
      }
      return res.data ?? []
    },
    enabled: userId > 0,
  })

  const deleteMutation = useMutation({
    mutationFn: async (tokenId: number) => {
      const res = await deleteUserDetailToken(userId, tokenId)
      if (!res.success) {
        throw new Error(res.message || 'Failed to delete API key')
      }
    },
    onSuccess: () => {
      toast.success(t('API key deleted'))
      setDeleteTarget(null)
      void tokensQuery.refetch()
    },
    onError: (err: any) => {
      toast.error(err?.message || t('Failed to delete API key'))
    },
  })

  const openEdit = (tok: UserDetailToken) => {
    setEditTarget(tok)
    setDrawerOpen(true)
  }

  const tokens = tokensQuery.data ?? []

  return (
    <>
      <Card>
        <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <KeyRound className='h-4 w-4' />
            {t('API Keys')} ({tokens.length})
          </CardTitle>
          <Button
            size='sm'
            onClick={() => {
              setEditTarget(null)
              setDrawerOpen(true)
            }}
          >
            <Plus className='size-4' />
            {t('Create API Key')}
          </Button>
        </CardHeader>
        <CardContent className='pt-0'>
          {tokensQuery.isLoading && (
            <div className='flex justify-center py-6'>
              <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
            </div>
          )}
          {!tokensQuery.isLoading && tokens.length === 0 && (
            <p className='text-muted-foreground text-sm'>
              {t('This user has no API keys.')}
            </p>
          )}
          {!tokensQuery.isLoading && tokens.length > 0 && (
            <div className='overflow-x-auto'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('Name')}</TableHead>
                    <TableHead>{t('API Key')}</TableHead>
                    <TableHead>{t('Status')}</TableHead>
                    <TableHead>{t('Group')}</TableHead>
                    <TableHead className='text-right'>
                      {t('Remaining')}
                    </TableHead>
                    <TableHead className='text-right'>{t('Used')}</TableHead>
                    <TableHead>{t('Created at')}</TableHead>
                    <TableHead className='text-right'>{t('Actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tokens.map((tok) => (
                    <TableRow key={tok.id}>
                      <TableCell className='text-sm font-medium'>
                        {tok.name}
                      </TableCell>
                      <TableCell className='text-muted-foreground font-mono text-xs'>
                        {revealed[tok.id] || tok.masked_key}
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={tok.status === 1 ? 'outline' : 'secondary'}
                          className='text-[10px]'
                        >
                          {tok.status === 1 && t('Enabled')}
                          {tok.status === 2 && t('Disabled')}
                          {tok.status !== 1 && tok.status !== 2 && t('Expired')}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-xs'>
                        {tok.group || '-'}
                      </TableCell>
                      <TableCell className='text-right font-mono text-xs'>
                        {tok.unlimited_quota
                          ? t('Unlimited')
                          : formatQuota(tok.remain_quota)}
                      </TableCell>
                      <TableCell className='text-right font-mono text-xs'>
                        {formatQuota(tok.used_quota)}
                      </TableCell>
                      <TableCell className='text-muted-foreground text-xs whitespace-nowrap'>
                        {tok.created_time
                          ? formatTimestamp(tok.created_time)
                          : '-'}
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='inline-flex items-center justify-end gap-1'>
                          <Button
                            variant='ghost'
                            size='icon'
                            aria-label={t('Reveal API Key')}
                            onClick={async () => {
                              if (revealed[tok.id]) {
                                setRevealed((values) => {
                                  const next = { ...values }
                                  delete next[tok.id]
                                  return next
                                })
                                return
                              }
                              try {
                                const response = await api.post(
                                  `/api/user/${userId}/tokens/${tok.id}/key`
                                )
                                if (!response.data.success) {
                                  throw new Error(response.data.message)
                                }
                                setRevealed((values) => ({
                                  ...values,
                                  [tok.id]: `sk-${response.data.data.key}`,
                                }))
                              } catch {
                                toast.error(t('Failed to load API key'))
                              }
                            }}
                          >
                            <Eye className='size-4' />
                          </Button>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            className='text-foreground h-7 w-7'
                            title={t('Edit')}
                            onClick={() => openEdit(tok)}
                          >
                            <Pencil className='h-3.5 w-3.5' />
                          </Button>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            className='text-foreground h-7 w-7'
                            title={t('Delete')}
                            onClick={() => setDeleteTarget(tok)}
                          >
                            <Trash2 className='h-3.5 w-3.5' />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <ApiKeysProvider>
        <ApiKeysMutateDrawer
          open={drawerOpen}
          onOpenChange={setDrawerOpen}
          currentRow={editTarget ?? undefined}
          adminUserId={userId}
          onSaved={() => void tokensQuery.refetch()}
        />
      </ApiKeysProvider>

      {/* Delete Confirm Dialog */}
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title={t('Delete API Key?')}
        desc={t('Are you sure you want to delete API key "{{name}}"?', {
          name: deleteTarget?.name || deleteTarget?.masked_key || '',
        })}
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => {
          if (deleteTarget) deleteMutation.mutate(deleteTarget.id)
        }}
        confirmText={t('Delete')}
      />
    </>
  )
}
