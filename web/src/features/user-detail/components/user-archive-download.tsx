import { useMutation } from '@tanstack/react-query'
import { Download, Loader2 } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import {
  downloadUserArchive,
  UserArchiveError,
  type UserArchiveFormat,
} from '../archive-api'

export function UserArchiveDownload(props: {
  userId: number
  targetRole: number
  username: string
}) {
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.auth.user)
  const [open, setOpen] = useState(false)
  const [format, setFormat] = useState<UserArchiveFormat>('zip')
  const request = useRef<AbortController | null>(null)
  const formatId = useId()
  const allowed = Boolean(
    currentUser &&
    currentUser.role > props.targetRole &&
    hasPermission(currentUser, ADMIN_PERMISSION_RESOURCES.USER, 'read') &&
    hasPermission(currentUser, ADMIN_PERMISSION_RESOURCES.LOG, 'read')
  )

  useEffect(
    () => () => {
      request.current?.abort()
    },
    [props.userId, currentUser?.id, allowed]
  )

  const mutation = useMutation({
    retry: false,
    mutationFn: async (submission: {
      controller: AbortController
      format: UserArchiveFormat
    }) => {
      const controller = submission.controller
      try {
        if (controller.signal.aborted) return
        const blob = await downloadUserArchive(
          props.userId,
          submission.format,
          controller.signal
        )
        if (controller.signal.aborted) return
        const url = URL.createObjectURL(blob)
        const anchor = document.createElement('a')
        try {
          anchor.href = url
          anchor.download = `user-${props.userId}-archive.${submission.format}`
          document.body.appendChild(anchor)
          anchor.click()
        } finally {
          anchor.remove()
          URL.revokeObjectURL(url)
        }
        setOpen(false)
      } catch (error) {
        if (!controller.signal.aborted) throw error
      } finally {
        if (request.current === controller) request.current = null
      }
      // Do not retain a sensitive archive Blob in the React Query cache.
    },
  })

  if (!allowed) return null

  const errors: Record<string, string> = {
    USER_ARCHIVE_INVALID: t('Choose a supported archive format and try again.'),
    USER_ARCHIVE_UNAVAILABLE: t(
      'This user is unavailable for archive download.'
    ),
    USER_ARCHIVE_FORBIDDEN: t(
      'You do not have permission to download this user archive.'
    ),
    USER_ARCHIVE_BUSY: t(
      'Another archive is being prepared or downloaded. Try again later.'
    ),
    USER_ARCHIVE_LIMIT: t(
      'The archive exceeds the export resource limits. No partial archive was produced.'
    ),
    USER_ARCHIVE_TIMEOUT: t(
      'Archive preparation timed out. No partial archive was produced.'
    ),
    USER_ARCHIVE_CANCELED: t('Archive preparation was canceled.'),
  }
  const errorCode =
    mutation.error instanceof UserArchiveError ? mutation.error.code : ''

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) request.current?.abort()
        if (next) mutation.reset()
        setOpen(next)
      }}
    >
      <DialogTrigger
        render={
          <Button variant='outline' size='sm' disabled={mutation.isPending} />
        }
      >
        <Download className='h-4 w-4' aria-hidden='true' />
        {t('Download user archive')}
      </DialogTrigger>
      <DialogContent
        showCloseButton={false}
        className='max-h-[90vh] overflow-y-auto sm:max-w-lg'
      >
        <DialogHeader>
          <DialogTitle>{t('Download user archive')}</DialogTitle>
          <DialogDescription>
            {t(
              'Prepare a retained-data archive for {{username}} (ID: {{id}}).',
              { username: props.username, id: props.userId }
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='text-muted-foreground space-y-3 text-sm'>
          <p>
            {t(
              'Sensitive account data, payment records and retained request contents are included. Store the archive securely. This download is audited.'
            )}
          </p>
          <p>
            {t(
              'Credentials and authentication secrets are excluded. Deleted, expired, redacted or previously truncated data cannot be recovered. See manifest.json for coverage and omissions.'
            )}
          </p>
          <p>
            {t(
              'Usage logs and request payloads are exported as separate English TXT files. Usage files link to their payload file.'
            )}
          </p>
          <p>
            {t(
              'ZIP, TAR and TAR.GZ are supported. RAR and 7Z are not available.'
            )}
          </p>
        </div>
        <div className='grid gap-2'>
          <label htmlFor={formatId} className='text-sm font-medium'>
            {t('Archive format')}
          </label>
          <Select
            value={format}
            disabled={mutation.isPending}
            onValueChange={(value) => {
              if (value === 'zip' || value === 'tar' || value === 'tar.gz') {
                setFormat(value)
              }
            }}
          >
            <SelectTrigger id={formatId} className='w-full'>
              <SelectValue>{format.toUpperCase()}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='zip'>ZIP</SelectItem>
              <SelectItem value='tar'>TAR</SelectItem>
              <SelectItem value='tar.gz'>TAR.GZ</SelectItem>
            </SelectContent>
          </Select>
        </div>
        {mutation.isPending && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t(
              'Preparing the archive may take several minutes. You can cancel before it is saved.'
            )}
          </p>
        )}
        {mutation.isError && (
          <p role='alert' className='text-destructive text-sm'>
            {Object.hasOwn(errors, errorCode)
              ? errors[errorCode]
              : t(
                  'The user archive could not be downloaded. Please try again.'
                )}
          </p>
        )}
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => {
              request.current?.abort()
              setOpen(false)
            }}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={mutation.isPending}
            onClick={() => {
              // Admit synchronously, before React Query schedules mutationFn or
              // React renders disabled controls, so rapid clicks share one job.
              if (!allowed || request.current) return
              const controller = new AbortController()
              request.current = controller
              mutation.mutate({ controller, format })
            }}
          >
            {mutation.isPending && (
              <Loader2 className='h-4 w-4 animate-spin' aria-hidden='true' />
            )}
            {mutation.isPending
              ? t('Preparing archive…')
              : t('Download archive')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
