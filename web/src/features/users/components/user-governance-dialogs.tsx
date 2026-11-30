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
import { AlertTriangle, Ban, Clock, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'

export type GovernanceActionMode = 'ban' | 'suspend' | 'warn' | null

interface UserGovernanceActionDialogProps {
  open: boolean
  mode: GovernanceActionMode
  userId: number
  username: string
  onOpenChange: (open: boolean) => void
  onSuccess?: () => void
}

export function UserGovernanceActionDialog({
  open,
  mode,
  userId,
  username,
  onOpenChange,
  onSuccess,
}: UserGovernanceActionDialogProps) {
  const { t } = useTranslation()
  const [reason, setReason] = useState('')
  const [untilDateTime, setUntilDateTime] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleClose = (next: boolean) => {
    if (!next && !submitting) {
      setReason('')
      setUntilDateTime('')
    }
    onOpenChange(next)
  }

  const handleSubmit = async () => {
    if (!mode) return
    if (!Number.isFinite(userId) || userId <= 0) {
      toast.error(t('This action is not available for guest or deleted accounts'))
      return
    }
    const trimmed = reason.trim()
    if (!trimmed) {
      toast.error(t('Please enter a reason'))
      return
    }
    let untilTs = 0
    if ((mode === 'ban' || mode === 'suspend') && untilDateTime.trim()) {
      const parsed = Date.parse(untilDateTime)
      if (!Number.isFinite(parsed) || parsed <= Date.now()) {
        toast.error(t('Expiration date must be in the future'))
        return
      }
      untilTs = Math.floor(parsed / 1000)
    }
    setSubmitting(true)
    try {
      const endpoint =
        mode === 'ban'
          ? `/api/user/${userId}/ban`
          : mode === 'suspend'
            ? `/api/user/${userId}/suspend`
            : `/api/user/${userId}/warn`
      const payload =
        mode === 'warn' ? { reason: trimmed } : { reason: trimmed, until: untilTs }
      const res = await api.post<{ success: boolean; message?: string }>(
        endpoint,
        payload
      )
      if (!res.data?.success) {
        toast.error(res.data?.message || t('Operation failed'))
        return
      }
      toast.success(
        mode === 'ban'
          ? t('User banned and notified via email')
          : mode === 'suspend'
            ? t('User suspended and notified via email')
            : t('Warning sent to user')
      )
      setReason('')
      setUntilDateTime('')
      onOpenChange(false)
      onSuccess?.()
    } catch {
      toast.error(t('Operation failed'))
    } finally {
      setSubmitting(false)
    }
  }

  const title =
    mode === 'ban'
      ? t('Ban User')
      : mode === 'suspend'
        ? t('Suspend User')
        : t('Send Warning')

  const description =
    mode === 'ban'
      ? t(
          'Restrict "{{username}}" from using the API and standard console. They will still be able to sign in to view the ban reason and open a support ticket if enabled.',
          { username }
        )
      : mode === 'suspend'
        ? t(
            'Temporarily suspend "{{username}}". API access is paused until expiration or manual unsuspension.',
            { username }
          )
        : t(
            'Send an official recorded warning to "{{username}}". An email notification will be delivered automatically.',
            { username }
          )

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            {mode === 'ban' && <Ban className='h-4 w-4' />}
            {mode === 'suspend' && <Clock className='h-4 w-4' />}
            {mode === 'warn' && <AlertTriangle className='h-4 w-4' />}
            {title}
          </DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4 py-2'>
          <div className='space-y-1.5'>
            <Label>{t('Reason')} *</Label>
            <Textarea
              rows={3}
              value={reason}
              disabled={submitting}
              placeholder={t('Describe the policy violation or reason...')}
              onChange={(e) => setReason(e.target.value)}
            />
          </div>

          {(mode === 'ban' || mode === 'suspend') && (
            <div className='space-y-1.5'>
              <Label>
                {mode === 'ban'
                  ? t('Unban Date (Optional)')
                  : t('Suspension End Date (Optional)')}
              </Label>
              <Input
                type='datetime-local'
                value={untilDateTime}
                disabled={submitting}
                onChange={(e) => setUntilDateTime(e.target.value)}
              />
              <p className='text-muted-foreground text-xs'>
                {mode === 'ban'
                  ? t('Leave blank for a permanent ban.')
                  : t('Leave blank to suspend until lifted manually.')}
              </p>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button
            variant='outline'
            disabled={submitting}
            onClick={() => handleClose(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            variant={mode === 'ban' ? 'destructive' : 'default'}
            disabled={submitting || !reason.trim()}
            onClick={() => void handleSubmit()}
          >
            {submitting && <Loader2 className='mr-1.5 h-4 w-4 animate-spin' />}
            {title}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
