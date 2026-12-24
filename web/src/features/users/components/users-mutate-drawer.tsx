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
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { Loader2, Pencil } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  SideDrawerSection,
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { getAllChannels } from '@/features/channels/api'
import { useSiteModelOptions } from '@/features/channels/hooks/use-site-model-options'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  EMPTY_PERMISSION_CATALOG,
  hasPermission,
  normalizeAdminPermissions,
} from '@/lib/admin-permissions'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import {
  formatQuota,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import {
  createUser,
  updateUser,
  getUser,
  getGroups,
  getPermissionCatalog,
  getUserBlocklist,
  updateUserBlocklist,
  setUserReferralBalance,
} from '../api'
import { BINDING_FIELDS, ERROR_MESSAGES, SUCCESS_MESSAGES } from '../constants'
import {
  userFormSchema,
  type UserFormValues,
  USER_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformUserToFormDefaults,
} from '../lib'
import type { User } from '../types'
import { UserQuotaDialog } from './user-quota-dialog'
import { useUsers } from './users-provider'

type UsersMutateDrawerProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  currentRow?: User
}

export function UsersMutateDrawer({
  open,
  onOpenChange,
  currentRow,
}: UsersMutateDrawerProps) {
  const { t } = useTranslation()
  const isUpdate = !!currentRow
  const userId = currentRow?.id
  const { triggerRefresh } = useUsers()
  const currentUser = useAuthStore((s) => s.auth.user)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [quotaDialogOpen, setQuotaDialogOpen] = useState(false)
  const [tokenBalance, setTokenBalance] = useState(0)
  const [requestBalance, setRequestBalance] = useState(0)
  // The blocklist of the target user. An administrator decides which channels
  // and models one account may not use; the user cannot lift it.
  const [blockedChannels, setBlockedChannels] = useState<number[]>([])
  const [blockedModels, setBlockedModels] = useState<string[]>([])
  const [loadedUser, setLoadedUser] = useState<number | 'error' | null>(null)
  const waitingForUser = isUpdate && loadedUser !== currentRow.id
  // The referral reward balance of the user: the real balance and the
  // displayed balance, as the plain wallet and the wallet screen see them.
  // Edited here to absolute values; the plain wallet is not affected.
  const [referralReal, setReferralReal] = useState(0)
  const [referralDisplay, setReferralDisplay] = useState(0)
  const [referralSaving, setReferralSaving] = useState(false)

  // Fetch groups
  const { data: groupsData } = useQuery({
    queryKey: ['groups'],
    queryFn: getGroups,
    staleTime: 5 * 60 * 1000,
  })

  const groups = groupsData?.data || []

  // The two selectors of the blocklist. Both lists are large (an installation
  // runs a thousand models), so the selector searches rather than lists.
  const { data: blocklistChannels } = useQuery({
    queryKey: ['channels-for-blocklist'],
    queryFn: () => getAllChannels(),
    enabled: open && isUpdate,
    staleTime: 5 * 60 * 1000,
  })
  const { modelOptions, modelEmptyText } = useSiteModelOptions(open && isUpdate)
  const channelList = blocklistChannels?.data?.items ?? []
  const channelOptions = channelList.map((channel) => ({
    value: String(channel.id),
    label: `#${channel.id} · ${channel.name}`,
  }))

  // Permission catalog is owned by the backend; fetched once and reused.
  const { data: permissionCatalog = EMPTY_PERMISSION_CATALOG } = useQuery({
    queryKey: ['admin-permission-catalog'],
    queryFn: getPermissionCatalog,
    staleTime: 5 * 60 * 1000,
  })

  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: USER_FORM_DEFAULT_VALUES,
  })

  // Load existing data when updating
  useEffect(() => {
    let cancelled = false
    setLoadedUser(null)
    if (open && userId !== undefined) {
      setBlockedChannels([])
      setBlockedModels([])
      Promise.all([getUser(userId), getUserBlocklist(userId)])
        .then(([result, list]) => {
          if (cancelled) return
          if (!result.success || !result.data || !list.success || !list.data) {
            setLoadedUser('error')
            return
          }
          form.reset(transformUserToFormDefaults(result.data))
          setTokenBalance(result.data.tokens_balance ?? 0)
          setRequestBalance(result.data.requests_balance ?? 0)
          setReferralReal(quotaUnitsToDollars(result.data.referral_quota ?? 0))
          setReferralDisplay(
            quotaUnitsToDollars(result.data.referral_display ?? 0)
          )
          setBlockedChannels(list.data.blocked_channels ?? [])
          setBlockedModels(list.data.blocked_models ?? [])
          setLoadedUser(userId)
        })
        .catch(() => {
          if (!cancelled) setLoadedUser('error')
        })
    } else if (open) {
      // For create, reset to defaults
      form.reset(USER_FORM_DEFAULT_VALUES)
      setBlockedChannels([])
      setBlockedModels([])
      setTokenBalance(0)
      setRequestBalance(0)
      setReferralReal(0)
      setReferralDisplay(0)
    }
    return () => {
      cancelled = true
    }
  }, [open, userId, form])

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'

  const currentQuotaRaw = form.watch('quota_dollars') || 0
  const selectedRole = form.watch('role')
  const canEditAdminPermissions = currentUser?.role === ROLE.SUPER_ADMIN
  const targetIsAdmin = (selectedRole ?? currentRow?.role ?? 0) >= ROLE.ADMIN

  const saveReferralBalance = async () => {
    if (!currentRow) return
    setReferralSaving(true)
    try {
      const result = await setUserReferralBalance({
        id: currentRow.id,
        action: 'set_referral_balance',
        value: parseQuotaFromDollars(referralReal),
        display: parseQuotaFromDollars(referralDisplay),
      })
      if (result.success) {
        toast.success(t('Referral balance updated'))
        triggerRefresh()
        getUser(currentRow.id)
          .then((fresh) => {
            if (fresh.success && fresh.data) {
              setReferralReal(
                quotaUnitsToDollars(fresh.data.referral_quota ?? 0)
              )
              setReferralDisplay(
                quotaUnitsToDollars(fresh.data.referral_display ?? 0)
              )
            }
          })
          .catch(handleServerError)
      } else {
        toast.error(result.message || t('Failed to update referral balance'))
      }
    } catch {
      toast.error(t('Failed to update referral balance'))
    } finally {
      setReferralSaving(false)
    }
  }

  const onSubmit = async (data: UserFormValues) => {
    if (waitingForUser) return
    if (!isUpdate) {
      const passwordLength = data.password?.length || 0
      if (passwordLength < 8 || passwordLength > 20) {
        form.setError('password', {
          type: 'manual',
          message: t('Password must be between 8 and 20 characters'),
        })
        return
      }
    }

    setIsSubmitting(true)
    try {
      const payload = transformFormDataToPayload(
        data,
        currentRow?.id,
        permissionCatalog
      )
      const result = isUpdate
        ? await updateUser(payload as typeof payload & { id: number })
        : await createUser(payload)

      if (result.success && isUpdate && currentRow) {
        const blocklist = await updateUserBlocklist(currentRow.id, {
          blocked_channels: blockedChannels,
          blocked_models: blockedModels,
        })
        if (!blocklist.success) {
          toast.error(
            blocklist.message || t('Failed to save the blocklist of the user')
          )
          return
        }
      }

      if (result.success) {
        toast.success(
          isUpdate
            ? t(SUCCESS_MESSAGES.USER_UPDATED)
            : t(SUCCESS_MESSAGES.USER_CREATED)
        )
        onOpenChange(false)
        triggerRefresh()
      } else {
        toast.error(
          result.message ||
            (isUpdate
              ? t(ERROR_MESSAGES.UPDATE_FAILED)
              : t(ERROR_MESSAGES.CREATE_FAILED))
        )
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const refreshUserData = async () => {
    if (!currentRow) return
    const result = await getUser(currentRow.id)
    if (result.success && result.data) {
      form.reset(transformUserToFormDefaults(result.data))
      setTokenBalance(result.data.tokens_balance ?? 0)
      setRequestBalance(result.data.requests_balance ?? 0)
    }
    triggerRefresh()
  }

  return (
    <>
      <Sheet
        open={open}
        onOpenChange={(v) => {
          onOpenChange(v)
          if (!v) {
            form.reset()
          }
        }}
      >
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[600px]')}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>
              {isUpdate ? t('Update') : t('Create')} {t('User')}
            </SheetTitle>
            <SheetDescription>
              {isUpdate
                ? t('Update the user by providing necessary info.')
                : t('Add a new user by providing necessary info.')}
            </SheetDescription>
          </SheetHeader>
          <Form {...form}>
            <form
              id='user-form'
              onSubmit={form.handleSubmit(onSubmit)}
              className={sideDrawerFormClassName()}
            >
              {/* Basic Information */}
              <SideDrawerSection>
                <h3 className='text-sm font-medium'>
                  {t('Basic Information')}
                </h3>

                <FormField
                  control={form.control}
                  name='username'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Username')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter username')}
                          disabled={isUpdate}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='role'
                  render={({ field }) => {
                    const isTargetRoot = currentRow?.role === ROLE.SUPER_ADMIN
                    const isCallerRoot = currentUser?.role === ROLE.SUPER_ADMIN
                    const roleOptions = [
                      { value: '1', label: t('Common User') },
                      { value: '5', label: t('Reseller') },
                      ...(isCallerRoot
                        ? [{ value: '10', label: t('Admin') }]
                        : []),
                    ]
                    if (
                      field.value === 10 &&
                      !roleOptions.some((o) => o.value === '10')
                    ) {
                      roleOptions.push({ value: '10', label: t('Admin') })
                    }

                    return (
                      <FormItem>
                        <FormLabel>{t('Role')}</FormLabel>
                        <Select
                          items={roleOptions}
                          onValueChange={(value) =>
                            value !== null && field.onChange(parseInt(value))
                          }
                          value={String(field.value)}
                          disabled={isTargetRoot}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('Select a role')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              {roleOptions.map((opt) => (
                                <SelectItem key={opt.value} value={opt.value}>
                                  {opt.label}
                                </SelectItem>
                              ))}
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormDescription>
                          {t("Set the user's role (cannot be Root)")}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )
                  }}
                />

                <FormField
                  control={form.control}
                  name='display_name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Display Name')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          placeholder={t('Enter display name')}
                        />
                      </FormControl>
                      <FormDescription>
                        {t('Leave empty to use username')}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='password'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('Password')}</FormLabel>
                      <FormControl>
                        <Input
                          {...field}
                          type='password'
                          placeholder={
                            isUpdate
                              ? t('Leave empty to keep unchanged')
                              : t('Enter password (8-20 characters)')
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SideDrawerSection>

              {/* Group & Quota Settings (Update only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>{t('Group & Quota')}</h3>

                  <FormField
                    control={form.control}
                    name='group'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Group')}</FormLabel>
                        <Select
                          items={groups.map((group) => ({
                            value: group,
                            label: group,
                          }))}
                          onValueChange={field.onChange}
                          value={field.value}
                        >
                          <FormControl>
                            <SelectTrigger>
                              <SelectValue placeholder={t('Select a group')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent alignItemWithTrigger={false}>
                            <SelectGroup>
                              {groups.map((group) => (
                                <SelectItem key={group} value={group}>
                                  {group}
                                </SelectItem>
                              ))}
                            </SelectGroup>
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='quota_dollars'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {t('Remaining Quota ({{currency}})', {
                            currency: currencyLabel,
                          })}
                        </FormLabel>
                        <div className='flex gap-2'>
                          <FormControl>
                            <Input
                              value={
                                tokensOnly
                                  ? String(field.value || 0)
                                  : (field.value || 0).toFixed(6)
                              }
                              readOnly
                              className='flex-1'
                            />
                          </FormControl>
                          <Button
                            type='button'
                            variant='outline'
                            onClick={() => setQuotaDialogOpen(true)}
                          >
                            <Pencil className='mr-1 h-4 w-4' />
                            {t('Adjust Quota')}
                          </Button>
                        </div>
                        <FormDescription>
                          {formatQuota(parseQuotaFromDollars(field.value || 0))}
                        </FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name='remark'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Remark')}</FormLabel>
                        <FormControl>
                          <Textarea
                            {...field}
                            placeholder={t(
                              'Admin notes (only visible to admins)'
                            )}
                            rows={3}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </SideDrawerSection>
              )}

              {/* Referral reward balance (Update only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>
                    {t('Referral Balance')}
                  </h3>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'The referral reward balance of the user. It is spent before the plain wallet and it is shown in the wallet at the display amount. Editing writes absolute values; the plain wallet is not affected. Only what was earned through referrals is reserved this way; top-ups and coupons behave like always.'
                    )}
                  </p>
                  <div className='grid gap-3 sm:grid-cols-2'>
                    <div className='space-y-1'>
                      <Label className='text-xs'>
                        {t('Real balance ({{currency}})', {
                          currency: currencyLabel,
                        })}
                      </Label>
                      <Input
                        type='number'
                        min={0}
                        step='any'
                        value={referralReal}
                        onChange={(event) =>
                          setReferralReal(Number(event.target.value) || 0)
                        }
                      />
                      <p className='text-muted-foreground text-[11px]'>
                        {formatQuota(parseQuotaFromDollars(referralReal))}
                      </p>
                    </div>
                    <div className='space-y-1'>
                      <Label className='text-xs'>
                        {t('Display balance ({{currency}})', {
                          currency: currencyLabel,
                        })}
                      </Label>
                      <Input
                        type='number'
                        min={0}
                        step='any'
                        value={referralDisplay}
                        onChange={(event) =>
                          setReferralDisplay(Number(event.target.value) || 0)
                        }
                      />
                      <p className='text-muted-foreground text-[11px]'>
                        {formatQuota(parseQuotaFromDollars(referralDisplay))}
                      </p>
                    </div>
                  </div>
                  <div>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={referralSaving || waitingForUser}
                      onClick={() => void saveReferralBalance()}
                    >
                      {referralSaving && (
                        <Loader2 className='mr-1 h-4 w-4 animate-spin' />
                      )}
                      {t('Save referral balance')}
                    </Button>
                  </div>
                </SideDrawerSection>
              )}

              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>{t('Blocklist')}</h3>
                  {loadedUser === 'error' && (
                    <p role='alert' className='text-destructive'>
                      {t('Failed to load')}
                    </p>
                  )}
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Channels and models this user may not use. The relay never routes a request of the user through them, not even by the fallback chain, and the user cannot lift the block.'
                    )}
                  </p>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('Blocked channels')}</Label>
                    <MultiSelect
                      disabled={waitingForUser}
                      emptyText={t('No channel matches the search')}
                      onChange={(values) =>
                        setBlockedChannels(
                          values
                            .map((value) => Number(value))
                            .filter(
                              (value) => Number.isFinite(value) && value > 0
                            )
                        )
                      }
                      options={channelOptions}
                      placeholder={t('Search channels...')}
                      selected={blockedChannels.map(String)}
                    />
                  </div>

                  <div className='space-y-1'>
                    <Label className='text-xs'>{t('Blocked models')}</Label>
                    <MultiSelect
                      aria-label={t('Blocked models')}
                      disabled={waitingForUser}
                      emptyText={modelEmptyText}
                      onChange={setBlockedModels}
                      options={modelOptions}
                      placeholder={t('Search models...')}
                      selected={blockedModels}
                    />
                  </div>
                </SideDrawerSection>
              )}

              {canEditAdminPermissions &&
                targetIsAdmin &&
                permissionCatalog.resources.length > 0 && (
                  <SideDrawerSection>
                    <h3 className='text-sm font-medium'>
                      {t('Admin Permissions')}
                    </h3>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Default administrator permissions can be overridden for this user.'
                      )}
                    </p>
                    <FormField
                      control={form.control}
                      name='admin_permissions'
                      render={({ field }) => {
                        const selected = normalizeAdminPermissions(
                          field.value,
                          permissionCatalog
                        )
                        return (
                          <FormItem>
                            <div className='space-y-3'>
                              {permissionCatalog.resources.map((resource) => (
                                <div
                                  key={resource.resource}
                                  className='space-y-2 rounded-md border p-3'
                                >
                                  <div className='text-sm font-medium'>
                                    {t(resource.label_key)}
                                  </div>
                                  <div className='space-y-2'>
                                    {resource.actions.map((option) => (
                                      <label
                                        key={option.action}
                                        className='flex items-start gap-3'
                                      >
                                        <Checkbox
                                          checked={
                                            selected[resource.resource]?.[
                                              option.action
                                            ] === true
                                          }
                                          onCheckedChange={(checked) => {
                                            field.onChange({
                                              ...selected,
                                              [resource.resource]: {
                                                ...selected[resource.resource],
                                                [option.action]:
                                                  checked === true,
                                              },
                                            })
                                          }}
                                        />
                                        <span className='flex flex-col gap-1'>
                                          <span className='text-sm font-medium'>
                                            {t(option.label_key)}
                                          </span>
                                          <span className='text-muted-foreground text-xs'>
                                            {t(option.description_key)}
                                          </span>
                                        </span>
                                      </label>
                                    ))}
                                  </div>
                                </div>
                              ))}
                            </div>
                            <FormMessage />
                          </FormItem>
                        )
                      }}
                    />
                    {currentUser && (
                      <p className='text-muted-foreground text-xs'>
                        {hasPermission(
                          currentUser,
                          ADMIN_PERMISSION_RESOURCES.CHANNEL,
                          ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
                        )
                          ? t(
                              'Your account can edit sensitive channel settings.'
                            )
                          : t(
                              'Your account cannot edit sensitive channel settings.'
                            )}
                      </p>
                    )}
                  </SideDrawerSection>
                )}

              {/* Binding Information (Read-only) */}
              {isUpdate && (
                <SideDrawerSection>
                  <h3 className='text-sm font-medium'>
                    {t('Binding Information')}
                  </h3>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Third-party account bindings (read-only, managed by user in profile settings)'
                    )}
                  </p>

                  <div className='flex flex-col gap-3'>
                    {BINDING_FIELDS.map(({ key, label }) => (
                      <div key={key}>
                        <Label className='text-muted-foreground text-xs'>
                          {t(label)}
                        </Label>
                        <Input
                          value={
                            (currentRow?.[key as keyof User] as string) || '-'
                          }
                          disabled
                          className='mt-1'
                        />
                      </div>
                    ))}
                  </div>
                </SideDrawerSection>
              )}
            </form>
          </Form>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <SheetClose render={<Button variant='outline' />}>
              {t('Close')}
            </SheetClose>
            <Button
              form='user-form'
              type='submit'
              disabled={isSubmitting || waitingForUser}
            >
              {isSubmitting ? t('Saving...') : t('Save changes')}
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>

      {/* Adjust Quota Dialog */}
      {currentRow && (
        <UserQuotaDialog
          open={quotaDialogOpen}
          onOpenChange={setQuotaDialogOpen}
          userId={currentRow.id}
          currentQuota={parseQuotaFromDollars(currentQuotaRaw || 0)}
          currentTokens={tokenBalance}
          currentRequests={requestBalance}
          onSuccess={refreshUserData}
        />
      )}
    </>
  )
}
