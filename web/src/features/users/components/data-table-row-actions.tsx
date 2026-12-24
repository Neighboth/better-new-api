import { useNavigate } from '@tanstack/react-router'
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
import type { Row } from '@tanstack/react-table'
import {
  Pencil,
  Eye,
  Trash2,
  Power,
  PowerOff,
  ArrowUp,
  ArrowDown,
  KeyRound,
  ShieldAlert,
  Link2,
  CreditCard,
  AlertTriangle,
  Ban,
  Clock,
  CheckCircle2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTableRowActionMenu } from '@/components/data-table/core/row-action-menu'
import { Button } from '@/components/ui/button'
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { UserSubscriptionsDialog } from '@/features/subscriptions/components/dialogs/user-subscriptions-dialog'
import {
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { manageUser, resetUserPasskey, resetUserTwoFA } from '../api'
import {
  USER_STATUS,
  USER_ROLE,
  ERROR_MESSAGES,
  isUserDeleted,
} from '../constants'
import { getUserActionMessage } from '../lib'
import type { User, ManageUserAction } from '../types'
import { UserBindingDialog } from './dialogs/user-binding-dialog'
import {
  UserGovernanceActionDialog,
  type GovernanceActionMode,
} from './user-governance-dialogs'
import { useUsers } from './users-provider'

interface DataTableRowActionsProps {
  row: Row<User>
}

export function DataTableRowActions({ row }: DataTableRowActionsProps) {
  const { t } = useTranslation()
  const user = row.original
  const currentUser = useAuthStore((s) => s.auth.user)
  const canWrite = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.USER,
    'write'
  )
  const canDelete = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.USER,
    'delete'
  )
  const { setOpen, setCurrentRow, triggerRefresh } = useUsers()
  const navigate = useNavigate()
  const [resetPasskeyOpen, setResetPasskeyOpen] = useState(false)
  const [resetTwoFAOpen, setResetTwoFAOpen] = useState(false)
  const [bindingDialogOpen, setBindingDialogOpen] = useState(false)
  const [subscriptionsDialogOpen, setSubscriptionsDialogOpen] = useState(false)
  const [govMode, setGovMode] = useState<GovernanceActionMode>(null)

  const handleLiftRestriction = async (kind: 'unban' | 'unsuspend') => {
    try {
      const res = await api.post<{ success: boolean; message?: string }>(
        `/api/user/${user.id}/${kind}`
      )
      if (res.data?.success) {
        toast.success(
          kind === 'unban' ? t('User unbanned') : t('User unsuspended')
        )
        triggerRefresh()
      } else {
        toast.error(res.data?.message || t('Operation failed'))
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    }
  }

  const handleEdit = () => {
    setCurrentRow(user)
    setOpen('update')
  }

  const handleDelete = () => {
    setCurrentRow(user)
    setOpen('delete')
  }

  const handleManage = async (action: Exclude<ManageUserAction, 'delete'>) => {
    try {
      const result = await manageUser(user.id, action)
      if (result.success) {
        toast.success(t(getUserActionMessage(action)))
        triggerRefresh()
      } else {
        toast.error(
          result.message || t('Failed to {{action}} user', { action })
        )
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    }
  }

  const handleResetPasskey = async () => {
    try {
      const result = await resetUserPasskey(user.id)
      if (result.success) {
        toast.success(t('Passkey reset successfully'))
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to reset Passkey'))
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setResetPasskeyOpen(false)
    }
  }

  const handleResetTwoFA = async () => {
    try {
      const result = await resetUserTwoFA(user.id)
      if (result.success) {
        toast.success(t('Two-factor authentication reset'))
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to reset 2FA'))
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setResetTwoFAOpen(false)
    }
  }

  const isDisabled = user.status === USER_STATUS.DISABLED
  const isRoot = user.role === USER_ROLE.ROOT

  if (isUserDeleted(user)) {
    return (
      <div className='-ml-1.5 flex items-center gap-1'>
        <Button
          variant='ghost'
          size='sm'
          className='h-8 gap-1.5 px-2 text-xs'
          onClick={() =>
            navigate({ to: '/users/$id', params: { id: String(user.id) } })
          }
          aria-label={t('User details')}
        >
          <Eye className='size-3.5' />
          {t('Details')}
        </Button>
        {canDelete && currentUser && currentUser.role > user.role && (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant='ghost'
                  size='icon-sm'
                  className='text-destructive hover:text-destructive'
                  onClick={handleDelete}
                  aria-label={t('Permanently delete')}
                  title={t('Permanently delete')}
                >
                  <Trash2 className='size-3.5' />
                </Button>
              }
            >
              <TooltipContent>{t('Permanently delete')}</TooltipContent>
            </TooltipTrigger>
          </Tooltip>
        )}
      </div>
    )
  }

  return (
    <div className='-ml-1.5 flex items-center gap-1'>
      <Button
        variant='ghost'
        size='sm'
        className='h-8 gap-1.5 px-2 text-xs'
        onClick={() =>
          navigate({ to: '/users/$id', params: { id: String(user.id) } })
        }
        aria-label={t('User details')}
      >
        <Eye className='size-3.5' />
        {t('Details')}
      </Button>

      {canWrite && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant='ghost'
                size='icon-sm'
                onClick={handleEdit}
                aria-label={t('Edit')}
              />
            }
          >
            <Pencil />
          </TooltipTrigger>
          <TooltipContent>{t('Edit')}</TooltipContent>
        </Tooltip>
      )}

      <DataTableRowActionMenu
        ariaLabel={t('Open menu')}
        contentClassName='w-48'
      >
        {canWrite && isDisabled && (
          <DropdownMenuItem onClick={() => handleManage('enable')}>
            {t('Enable')}
            <DropdownMenuShortcut>
              <Power size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        )}

        {canWrite && !isDisabled && (
          <DropdownMenuItem
            onClick={() => handleManage('disable')}
            disabled={isRoot}
          >
            {t('Disable')}
            <DropdownMenuShortcut>
              <PowerOff size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        )}

        {canWrite &&
          !isRoot &&
          (user.role === USER_ROLE.ADMIN ||
            user.role === USER_ROLE.RESELLER) && (
            <DropdownMenuItem onClick={() => handleManage('demote')}>
              {t('Demote')}
              <DropdownMenuShortcut>
                <ArrowDown size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>
          )}

        {canWrite &&
          (user.role === USER_ROLE.USER ||
            user.role === USER_ROLE.RESELLER) && (
            <DropdownMenuItem onClick={() => handleManage('promote')}>
              {t('Promote')}
              <DropdownMenuShortcut>
                <ArrowUp size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>
          )}

        <DropdownMenuItem
          onSelect={(event) => {
            event.preventDefault()
            setBindingDialogOpen(true)
          }}
        >
          {t('Manage Bindings')}
          <DropdownMenuShortcut>
            <Link2 size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>

        <DropdownMenuItem
          onSelect={(event) => {
            event.preventDefault()
            setSubscriptionsDialogOpen(true)
          }}
        >
          {t('Manage Subscriptions')}
          <DropdownMenuShortcut>
            <CreditCard size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>

        <DropdownMenuSeparator />

        {canWrite && !isRoot && (
          <>
            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setGovMode('warn')
              }}
            >
              {t('Send Warning')}
              <DropdownMenuShortcut>
                <AlertTriangle size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            {user.status === USER_STATUS.SUSPENDED ? (
              <DropdownMenuItem
                onClick={() => void handleLiftRestriction('unsuspend')}
              >
                {t('Unsuspend')}
                <DropdownMenuShortcut>
                  <CheckCircle2 size={16} />
                </DropdownMenuShortcut>
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem
                onSelect={(event) => {
                  event.preventDefault()
                  setGovMode('suspend')
                }}
              >
                {t('Suspend')}
                <DropdownMenuShortcut>
                  <Clock size={16} />
                </DropdownMenuShortcut>
              </DropdownMenuItem>
            )}

            {user.status === USER_STATUS.BANNED ? (
              <DropdownMenuItem
                onClick={() => void handleLiftRestriction('unban')}
              >
                {t('Unban')}
                <DropdownMenuShortcut>
                  <CheckCircle2 size={16} />
                </DropdownMenuShortcut>
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem
                onSelect={(event) => {
                  event.preventDefault()
                  setGovMode('ban')
                }}
              >
                {t('Ban')}
                <DropdownMenuShortcut>
                  <Ban size={16} />
                </DropdownMenuShortcut>
              </DropdownMenuItem>
            )}

            <DropdownMenuSeparator />
          </>
        )}

        <DropdownMenuItem
          onSelect={(event) => {
            event.preventDefault()
            setResetPasskeyOpen(true)
          }}
          disabled={isRoot}
        >
          {t('Reset Passkey')}
          <DropdownMenuShortcut>
            <KeyRound size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>

        <DropdownMenuItem
          onSelect={(event) => {
            event.preventDefault()
            setResetTwoFAOpen(true)
          }}
          disabled={isRoot}
        >
          {t('Reset 2FA')}
          <DropdownMenuShortcut>
            <ShieldAlert size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>

        {canDelete && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={handleDelete}
              className='text-destructive focus:text-destructive'
              disabled={isRoot}
            >
              {t('Delete')}
              <DropdownMenuShortcut>
                <Trash2 size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>
          </>
        )}
      </DataTableRowActionMenu>

      <ConfirmDialog
        open={resetPasskeyOpen}
        onOpenChange={setResetPasskeyOpen}
        title={t('Reset Passkey')}
        desc={t(
          'Reset Passkey for {{username}}? The user will need to register a new Passkey before using passwordless login.',
          { username: user.username }
        )}
        confirmText={t('Reset Passkey')}
        handleConfirm={handleResetPasskey}
      />

      <ConfirmDialog
        open={resetTwoFAOpen}
        onOpenChange={setResetTwoFAOpen}
        title={t('Reset Two-Factor Authentication')}
        desc={t(
          'Reset 2FA for {{username}}? The user must set up 2FA again to continue using it.',
          { username: user.username }
        )}
        confirmText={t('Reset 2FA')}
        handleConfirm={handleResetTwoFA}
      />

      <UserBindingDialog
        open={bindingDialogOpen}
        onOpenChange={setBindingDialogOpen}
        userId={user.id}
        onUnbindSuccess={triggerRefresh}
      />

      <UserSubscriptionsDialog
        open={subscriptionsDialogOpen}
        onOpenChange={setSubscriptionsDialogOpen}
        user={{ id: user.id, username: user.username }}
        onSuccess={triggerRefresh}
      />

      <UserGovernanceActionDialog
        open={Boolean(govMode)}
        mode={govMode}
        userId={user.id}
        username={user.username}
        onOpenChange={(open) => {
          if (!open) setGovMode(null)
        }}
        onSuccess={triggerRefresh}
      />
    </div>
  )
}
