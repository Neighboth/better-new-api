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
import { KeyRound, Loader2, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  deleteUserDetailToken,
  getUserDetailTokens,
  updateUserDetailToken,
  type UserDetailToken,
} from '../api'

export function UserApiKeysCard({ userId }: { userId: number }) {
  const { t } = useTranslation()
  const [editTarget, setEditTarget] = useState<UserDetailToken | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<UserDetailToken | null>(null)
  const [editName, setEditName] = useState('')
  const [editEnabled, setEditEnabled] = useState(true)
  const [editUnlimited, setEditUnlimited] = useState(false)
  const [editRemainQuota, setEditRemainQuota] = useState('')
  const [editGroup, setEditGroup] = useState('')

  const tokensQuery = useQuery({
    queryKey: ['user-detail-tokens', userId],
    queryFn: async () => {
      const res = await getUserDetailTokens(userId)
      if (!res.success) throw new Error(res.message || 'Failed to load API keys')
      return res.data ?? []
    },
    enabled: userId > 0,
  })

  const updateMutation = useMutation({
    mutationFn: async () => {
      if (!editTarget) return
      const payload: {
        name: string
        status: number
        unlimited_quota: boolean
        remain_quota?: number
        group: string
      } = {
        name: editName.trim(),
        status: editEnabled ? 1 : 2,
        unlimited_quota: editUnlimited,
        group: editGroup.trim(),
      }
      if (!editUnlimited) {
        const parsed = parseInt(editRemainQuota, 10)
        if (!Number.isNaN(parsed) && parsed >= 0) {
          payload.remain_quota = parsed
        }
      }
      const res = await updateUserDetailToken(userId, editTarget.id, payload)
      if (!res.success) throw new Error(res.message || 'Failed to update API key')
      return res.data
    },
    onSuccess: () => {
      toast.success(t('API key updated'))
      setEditTarget(null)
      void tokensQuery.refetch()
    },
    onError: (err: any) => {
      toast.error(err?.message || t('Failed to update API key'))
    },
  })

  const deleteMutation = useMutation({
    mutationFn: async (tokenId: number) => {
      const res = await deleteUserDetailToken(userId, tokenId)
      if (!res.success) throw new Error(res.message || 'Failed to delete API key')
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
    setEditName(tok.name)
    setEditEnabled(tok.status === 1)
    setEditUnlimited(Boolean(tok.unlimited_quota))
    setEditRemainQuota(String(tok.remain_quota ?? 0))
    setEditGroup(tok.group || '')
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
        </CardHeader>
        <CardContent className='pt-0'>
          {tokensQuery.isLoading ? (
            <div className='flex justify-center py-6'>
              <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
            </div>
          ) : tokens.length === 0 ? (
            <p className='text-muted-foreground text-sm'>
              {t('This user has no API keys.')}
            </p>
          ) : (
            <div className='overflow-x-auto'>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('Name')}</TableHead>
                    <TableHead>{t('API Key')}</TableHead>
                    <TableHead>{t('Status')}</TableHead>
                    <TableHead>{t('Group')}</TableHead>
                    <TableHead className='text-right'>{t('Remaining')}</TableHead>
                    <TableHead className='text-right'>{t('Used')}</TableHead>
                    <TableHead>{t('Created at')}</TableHead>
                    <TableHead className='text-right'>{t('Actions')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {tokens.map((tok) => (
                    <TableRow key={tok.id}>
                      <TableCell className='font-medium text-sm'>
                        {tok.name}
                      </TableCell>
                      <TableCell className='font-mono text-xs text-muted-foreground'>
                        {tok.masked_key}
                      </TableCell>
                      <TableCell>
                        <Badge
                          variant={tok.status === 1 ? 'outline' : 'secondary'}
                          className='text-[10px]'
                        >
                          {tok.status === 1
                            ? t('Enabled')
                            : tok.status === 2
                              ? t('Disabled')
                              : t('Expired')}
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
                      <TableCell className='text-xs whitespace-nowrap text-muted-foreground'>
                        {tok.created_time
                          ? formatTimestamp(tok.created_time)
                          : '-'}
                      </TableCell>
                      <TableCell className='text-right'>
                        <div className='inline-flex items-center justify-end gap-1'>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            className='h-7 w-7 text-foreground'
                            title={t('Edit')}
                            onClick={() => openEdit(tok)}
                          >
                            <Pencil className='h-3.5 w-3.5' />
                          </Button>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon'
                            className='h-7 w-7 text-foreground'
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

      {/* Edit User API Key Dialog */}
      <Dialog
        open={Boolean(editTarget)}
        onOpenChange={(open) => !open && setEditTarget(null)}
      >
        <DialogContent contentClassName='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('Edit API Key')}</DialogTitle>
          </DialogHeader>
          <div className='space-y-3 py-2'>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>{t('API Key')}</label>
              <Input
                value={editTarget?.masked_key ?? ''}
                disabled
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>{t('Name')}</label>
              <Input
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                placeholder={t('Key name')}
              />
            </div>
            <div className='space-y-1'>
              <label className='text-xs font-medium'>{t('Group')}</label>
              <Input
                value={editGroup}
                onChange={(e) => setEditGroup(e.target.value)}
                placeholder={t('Default group')}
              />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <span className='text-xs font-medium'>{t('Enabled')}</span>
              <Switch checked={editEnabled} onCheckedChange={setEditEnabled} />
            </div>
            <div className='flex items-center justify-between rounded-md border px-3 py-2'>
              <span className='text-xs font-medium'>{t('Unlimited Quota')}</span>
              <Switch
                checked={editUnlimited}
                onCheckedChange={setEditUnlimited}
              />
            </div>
            {!editUnlimited && (
              <div className='space-y-1'>
                <label className='text-xs font-medium'>
                  {t('Remaining Quota (raw units)')}
                </label>
                <Input
                  type='number'
                  min={0}
                  value={editRemainQuota}
                  onChange={(e) => setEditRemainQuota(e.target.value)}
                />
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setEditTarget(null)}>
              {t('Cancel')}
            </Button>
            <Button
              disabled={updateMutation.isPending || !editName.trim()}
              onClick={() => updateMutation.mutate()}
            >
              {updateMutation.isPending && (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              )}
              {t('Save')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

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
