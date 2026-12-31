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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { DialogClose } from '@/components/ui/dialog'

import { getReferralInvitees } from '../api'

const PAGE_SIZE = 20

export function ReferralInviteesDialog(props: {
  userID: number
  total: number
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [page, setPage] = useState(1)
  const query = useQuery({
    queryKey: ['wallet', 'referrals', props.userID, 'invitees', page],
    queryFn: () => getReferralInvitees(page, PAGE_SIZE),
    enabled: open,
    retry: false,
  })
  const pages = Math.max(
    1,
    Math.ceil((query.data?.total ?? props.total) / PAGE_SIZE)
  )

  return (
    <Dialog
      title={t('Invited users')}
      description={t('Only available accounts are shown.')}
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen)
        if (!nextOpen) setPage(1)
      }}
      trigger={
        <Button variant='link' className='h-auto p-0 text-xs'>
          {t('See more')}
        </Button>
      }
      showCloseButton={false}
      footer={
        <>
          <div className='flex flex-1 items-center justify-between gap-2'>
            <Button
              variant='outline'
              size='sm'
              disabled={page <= 1 || query.isFetching}
              onClick={() => setPage(page - 1)}
            >
              {t('Previous page')}
            </Button>
            <span role='status' className='text-xs tabular-nums'>
              {t('Page {{page}} of {{pages}}', { page, pages })}
            </span>
            <Button
              variant='outline'
              size='sm'
              disabled={page >= pages || query.isFetching || query.isError}
              onClick={() => setPage(page + 1)}
            >
              {t('Next page')}
            </Button>
          </div>
          <DialogClose render={<Button variant='outline' size='sm' />}>
            {t('Close')}
          </DialogClose>
        </>
      }
    >
      {query.isPending && <p role='status'>{t('Loading invited users…')}</p>}
      {query.isError && (
        <div role='alert'>
          <p>{t('Invited users could not be loaded.')}</p>
          <Button
            variant='outline'
            size='sm'
            onClick={() => void query.refetch()}
            disabled={query.isFetching}
          >
            {t('Retry')}
          </Button>
        </div>
      )}
      {!query.isError &&
        query.data &&
        (query.data.items.length > 0 ? (
          <ul className='list-disc space-y-2 ps-5'>
            {query.data.items.map((username) => (
              <li className='break-words' key={username}>
                {username}
              </li>
            ))}
          </ul>
        ) : (
          <p>{t('No invited users on this page.')}</p>
        ))}
    </Dialog>
  )
}
