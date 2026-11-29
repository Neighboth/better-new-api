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
import { useNavigate } from '@tanstack/react-router'
import { Mail, Plus, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { ADMIN_PERMISSION_RESOURCES, hasPermission } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import { useUsers } from './users-provider'

export function UsersPrimaryButtons() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((s) => s.auth.user)
  const canRead = hasPermission(user, ADMIN_PERMISSION_RESOURCES.USER, 'read')
  const canWrite = hasPermission(user, ADMIN_PERMISSION_RESOURCES.USER, 'write')
  const { setOpen, setCurrentRow, setMailOpen, setMailUserIds } = useUsers()

  if (!canWrite && !canRead) {
    return null
  }

  const handleCreate = () => {
    setCurrentRow(null)
    setOpen('create')
  }

  const handleMail = () => {
    // The dialog of the mail opens without a recipient: the administrator
    // chooses the users there or turns on every user of the site.
    setMailUserIds([])
    setMailOpen(true)
  }

  return (
    <div className='flex flex-wrap gap-2'>
      {canRead && (
        <Button
          size='sm'
          variant='outline'
          onClick={() => void navigate({ to: '/suspicious-events' })}
        >
          <ShieldAlert className='h-4 w-4 text-amber-600 dark:text-amber-400' />
          {t('Suspicious Events')}
        </Button>
      )}
      {canWrite && (
        <>
          <Button size='sm' variant='outline' onClick={handleMail}>
            <Mail className='h-4 w-4' />
            {t('Send mail')}
          </Button>
          <Button size='sm' onClick={handleCreate}>
            <Plus className='h-4 w-4' />
            {t('Add User')}
          </Button>
        </>
      )}
    </div>
  )
}
