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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  Eye,
  ImagePlus,
  Loader2,
  Mail,
  Search,
  Send,
  ShieldCheck,
  Square,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useDebounce } from '@/hooks'
import { cn } from '@/lib/utils'

import {
  getMailAudience,
  getMailCampaign,
  getMailRecipientsByIds,
  getMailStatus,
  listMailCampaigns,
  searchMailRecipients,
  sendMail,
  stopMailCampaign,
  uploadMailImage,
  type MailCampaign,
  type MailRecipientOption,
} from '../api'

const PAGE_SIZE = 50
const ACTIVE_CAMPAIGN_STATUSES = new Set(['queued', 'running', 'stopping'])
const TERMINAL_CAMPAIGN_STATUSES = new Set(['done', 'failed', 'stopped'])

function isActiveCampaign(campaign: MailCampaign | null): boolean {
  return Boolean(campaign && ACTIVE_CAMPAIGN_STATUSES.has(campaign.status))
}

function isTerminalCampaign(campaign: MailCampaign | null): boolean {
  return Boolean(campaign && TERMINAL_CAMPAIGN_STATUSES.has(campaign.status))
}

type MailDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The users that the table selected, the dialog starts with them. */
  initialUserIds?: number[]
  directRecipient?: { id: number; username: string; email: string }
}

/**
 * The dialog that writes a message to the users of the installation.
 *
 * The recipients are chosen on the server: the search asks the installation for
 * the next page of the users and the list of the users of the installation
 * never reaches the browser. An installation of a hundred thousand users opens
 * this page with the same payload as an installation of ten users.
 */
export function MailDialog({
  open,
  onOpenChange,
  initialUserIds = [],
  directRecipient,
}: MailDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [allUsers, setAllUsers] = useState(false)
  const [selected, setSelected] = useState<MailRecipientOption[]>([])
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [subject, setSubject] = useState('')
  const [content, setContent] = useState('')
  const [isHtml, setIsHtml] = useState(false)
  const [previewMode, setPreviewMode] = useState(false)
  const [promotional, setPromotional] = useState(false)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [sending, setSending] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [uploadingImage, setUploadingImage] = useState(false)
  const [campaign, setCampaign] = useState<MailCampaign | null>(null)

  const debouncedKeyword = useDebounce(keyword, 400)
  const selectedIds = useMemo(() => selected.map((user) => user.id), [selected])
  const idsKey = selectedIds.join(',')
  const startedRef = useRef(false)
  const recipientListRef = useRef<HTMLDivElement>(null)
  const imageInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (recipientListRef.current) {
      recipientListRef.current.scrollTop = 0
    }
  }, [page])

  const resetForm = useCallback(() => {
    setSubject('')
    setContent('')
    setIsHtml(false)
    setPreviewMode(false)
    setPromotional(false)
    setAdvancedOpen(false)
    setCampaign(null)
  }, [])

  // The dialog opens with the users of the table: the bulk action of the table
  // and the button of the header share the dialog. The names of the selected
  // users are read from the installation, the page never invents them.
  useEffect(() => {
    if (!open) {
      startedRef.current = false
      return
    }
    if (startedRef.current) return
    startedRef.current = true
    if (directRecipient) {
      setAllUsers(false)
      setSelected([])
      return
    }
    if (initialUserIds.length > 0) {
      setAllUsers(false)
      void getMailRecipientsByIds(initialUserIds).then((result) => {
        const items = result.data?.items ?? []
        setSelected(items)
      })
      return
    }
    // The button of the header opens an empty message, the selection of the
    // table does not follow the administrator into the next message.
    setSelected([])
    if (
      campaign &&
      (campaign.status === 'done' ||
        campaign.status === 'failed' ||
        campaign.status === 'stopped')
    ) {
      resetForm()
    }
  }, [open, initialUserIds, campaign, resetForm, directRecipient])

  const searchQuery = useQuery({
    queryKey: ['mail-recipients', debouncedKeyword, page],
    enabled: open && !allUsers && !directRecipient,
    queryFn: () => searchMailRecipients(debouncedKeyword, PAGE_SIZE, page),
    staleTime: 30 * 1000,
  })

  useEffect(() => {
    setPage(1)
  }, [debouncedKeyword])

  const audienceQuery = useQuery({
    queryKey: ['mail-audience', allUsers ? 'all' : idsKey],
    enabled: open && !directRecipient,
    queryFn: () => getMailAudience(allUsers ? [] : selectedIds),
    staleTime: 30 * 1000,
  })

  const statusQuery = useQuery({
    queryKey: ['mail-status'],
    enabled: open,
    queryFn: getMailStatus,
  })

  // A running or queued campaign belongs to the installation, not to the
  // browser tab: opening the dialog from another session or after a refresh
  // resumes the progress view instead of starting a new message.
  const campaignsQuery = useQuery({
    queryKey: ['mail-campaigns'],
    enabled: open && !directRecipient,
    queryFn: () => listMailCampaigns(5),
    staleTime: 0,
  })

  useEffect(() => {
    if (!open || directRecipient) return
    const campaigns = campaignsQuery.data?.data ?? []
    const active =
      campaigns.find(
        (item) => item.status === 'running' || item.status === 'stopping'
      ) ?? campaigns.find((item) => item.status === 'queued')
    if (active) {
      setCampaign((current) => (current?.id === active.id ? current : active))
    }
  }, [open, campaignsQuery.data, directRecipient])

  // The progress of the campaign is polled until the campaign stops.
  useEffect(() => {
    if (!isActiveCampaign(campaign) || !campaign) return
    const timer = setTimeout(async () => {
      const result = await getMailCampaign(campaign.id)
      if (result.success && result.data) setCampaign(result.data)
    }, 1500)
    return () => clearTimeout(timer)
  }, [campaign])

  const stopCampaign = useCallback(async () => {
    if (!campaign || !isActiveCampaign(campaign)) return
    setStopping(true)
    try {
      const result = await stopMailCampaign(campaign.id)
      if (result.success && result.data) {
        setCampaign(result.data)
        toast.success(t('Stopping the campaign...'))
      } else {
        toast.error(result.message || t('The campaign could not be stopped.'))
      }
    } catch {
      toast.error(t('The campaign could not be stopped.'))
    } finally {
      setStopping(false)
    }
  }, [campaign, t])

  const insertMailImage = useCallback(
    async (file: File) => {
      setUploadingImage(true)
      try {
        const result = await uploadMailImage(file)
        if (!result.success || !result.data?.url) {
          toast.error(result.message || t('The image could not be uploaded.'))
          return
        }
        const alt = file.name.replaceAll('"', '')
        const tag = `<img src="${result.data.url}" alt="${alt}" style="max-width:100%;height:auto" />`
        setIsHtml(true)
        setContent((previous) =>
          previous.trim() ? `${previous}\n${tag}` : tag
        )
        toast.success(t('Image inserted into the message.'))
      } catch {
        toast.error(t('The image could not be uploaded.'))
      } finally {
        setUploadingImage(false)
      }
    },
    [t]
  )

  const audience = audienceQuery.data?.data
  let recipientCount = 0
  if (directRecipient) {
    recipientCount = directRecipient.email ? 1 : 0
  } else if (allUsers) {
    recipientCount = promotional
      ? (audience?.marketing ?? 0)
      : (audience?.addresses ?? 0)
  } else {
    recipientCount = promotional
      ? (audience?.selected_marketing ?? 0)
      : (audience?.selected ?? 0)
  }

  const toggleRecipient = useCallback((user: MailRecipientOption) => {
    setSelected((current) => {
      const exists = current.some((item) => item.id === user.id)
      if (exists) return current.filter((item) => item.id !== user.id)
      return [...current, user]
    })
  }, [])

  const send = useCallback(
    async (test: boolean) => {
      if (!subject.trim()) {
        toast.error(t('The subject of the message is empty.'))
        return
      }
      if (!content.trim()) {
        toast.error(t('The message is empty.'))
        return
      }
      if (!test && !directRecipient && !allUsers && selected.length === 0) {
        toast.error(t('Select at least one user.'))
        return
      }
      setSending(true)
      try {
        const result = await sendMail({
          subject: subject.trim(),
          content,
          is_html: isHtml,
          promotional,
          all_users: directRecipient ? false : allUsers,
          user_ids: directRecipient || allUsers ? [] : selectedIds,
          direct_user_id: directRecipient?.id,
          test: directRecipient ? false : test,
        })
        if (!result.success) {
          toast.error(result.message || t('The message could not be sent.'))
          return
        }
        if (test) {
          toast.success(t('The test message left the server.'))
          return
        }
        toast.success(
          t('The message is being sent to {{count}} users.', {
            count: result.data?.total ?? recipientCount,
          })
        )
        if (result.data?.campaign_id) {
          const created = await getMailCampaign(result.data.campaign_id)
          if (created.success && created.data) setCampaign(created.data)
        }
        void queryClient.invalidateQueries({ queryKey: ['mail-audience'] })
      } catch {
        toast.error(t('The message could not be sent.'))
      } finally {
        setSending(false)
      }
    },
    [
      allUsers,
      content,
      directRecipient,
      isHtml,
      promotional,
      queryClient,
      recipientCount,
      selected.length,
      selectedIds,
      subject,
      t,
    ]
  )

  const results = searchQuery.data?.data?.items ?? []
  const mailStatus = statusQuery.data?.data
  const finished = isTerminalCampaign(campaign)
  const processed = campaign
    ? Math.min(
        campaign.total,
        campaign.sent + campaign.failed + campaign.skipped
      )
    : 0
  let campaignStatusLabel = t('The message is queued.')
  if (campaign?.status === 'running') {
    campaignStatusLabel = t('The message is being sent.')
  } else if (campaign?.status === 'stopping') {
    campaignStatusLabel = t('Stopping after the current message…')
  } else if (campaign?.status === 'stopped') {
    campaignStatusLabel = t('The message was stopped.')
  } else if (campaign?.status === 'done') {
    campaignStatusLabel = t('The message left the server.')
  } else if (campaign?.status === 'failed') {
    campaignStatusLabel = t('The message stopped with an error.')
  }
  const throttleMs = mailStatus?.throttle_ms ?? 100
  let campaignStatusIcon = <Loader2 className='size-4 animate-spin' />
  if (finished) {
    campaignStatusIcon =
      campaign?.status === 'done' ? (
        <CheckCircle2 className='size-4 text-emerald-500' />
      ) : (
        <AlertTriangle className='size-4 text-amber-500' />
      )
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        style={{ maxHeight: '90vh' }}
        className='flex max-h-[90vh] max-w-2xl flex-col overflow-hidden p-6 sm:max-w-2xl'
      >
        <DialogHeader className='shrink-0 pb-2'>
          <DialogTitle className='flex items-center gap-2'>
            <Mail className='size-4' />
            {t('Send mail')}
          </DialogTitle>
          <DialogDescription>
            {directRecipient
              ? t('This message is sent only to this user.')
              : t('Write a message to the users of the site.')}
          </DialogDescription>
        </DialogHeader>

        {campaign ? (
          <div className='space-y-3'>
            <div className='flex items-center gap-2 text-sm'>
              {campaignStatusIcon}
              <span className='font-medium'>{campaignStatusLabel}</span>
            </div>
            <div className='bg-muted h-2 overflow-hidden rounded-full'>
              <div
                className='bg-primary h-full transition-all'
                style={{
                  width: `${
                    campaign.total > 0
                      ? Math.min(
                          100,
                          Math.round(
                            ((campaign.sent + campaign.failed) /
                              campaign.total) *
                              100
                          )
                        )
                      : 0
                  }%`,
                }}
              />
            </div>
            <div className='text-muted-foreground grid grid-cols-2 gap-2 text-xs sm:grid-cols-4'>
              <div>
                {t('Recipients')}: <b>{campaign.total}</b>
              </div>
              <div>
                {t('Sent')}: <b className='text-emerald-600'>{campaign.sent}</b>
              </div>
              <div>
                {t('Failed')}: <b className='text-red-600'>{campaign.failed}</b>
              </div>
              <div>
                {t('Skipped')}: <b>{campaign.skipped}</b>
              </div>
            </div>
            <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs'>
              <span>
                {t('Message {{position}} of {{total}}', {
                  position: Math.min(campaign.total, processed + 1),
                  total: campaign.total,
                })}{' '}
                · {t('Pause between messages: {{ms}} ms', { ms: throttleMs })}
              </span>
              {isActiveCampaign(campaign) && (
                <Button
                  type='button'
                  size='sm'
                  variant='destructive'
                  disabled={stopping || campaign.status === 'stopping'}
                  onClick={() => void stopCampaign()}
                >
                  {stopping || campaign.status === 'stopping' ? (
                    <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                  ) : (
                    <Square className='mr-1.5 size-3.5' />
                  )}
                  {t('Stop sending')}
                </Button>
              )}
            </div>
            {campaign.last_error ? (
              <p className='text-destructive text-xs break-words'>
                {campaign.last_error}
              </p>
            ) : null}
            <DialogFooter>
              {!isActiveCampaign(campaign) && (
                <Button
                  variant='outline'
                  onClick={() => {
                    setCampaign(null)
                    resetForm()
                  }}
                >
                  {t('Write another message')}
                </Button>
              )}
              <Button onClick={() => onOpenChange(false)}>{t('Close')}</Button>
            </DialogFooter>
          </div>
        ) : (
          <div className='flex min-h-0 flex-1 flex-col overflow-hidden'>
            <div className='flex-1 space-y-4 overflow-y-auto pr-1.5'>
              {mailStatus && !mailStatus.configured ? (
                <div className='rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400'>
                  {t(
                    'The mail server is not configured. Set the SMTP settings before a message is sent.'
                  )}
                </div>
              ) : null}

              {/* Recipients */}
              {directRecipient ? (
                <div className='min-w-0 space-y-1 rounded-lg border p-3 text-sm'>
                  <Label>{t('Recipients')}</Label>
                  <p className='font-medium break-words'>
                    {directRecipient.username}
                  </p>
                  <p className='text-muted-foreground break-words'>
                    {directRecipient.email}
                  </p>
                </div>
              ) : (
                <div className='space-y-2'>
                  <div className='flex items-center justify-between'>
                    <Label>{t('Recipients')}</Label>
                    <div className='text-muted-foreground text-xs'>
                      {t('{{count}} users will receive the message.', {
                        count: recipientCount,
                      })}
                    </div>
                  </div>

                  <label className='flex items-center gap-2 text-sm'>
                    <Checkbox
                      checked={allUsers}
                      onCheckedChange={(value) => setAllUsers(value === true)}
                    />
                    {t('All users')}
                    {promotional && audience ? (
                      <Badge variant='secondary' className='ml-1 text-[10px]'>
                        {t('{{count}} of {{total}} accept the announcements', {
                          count: audience.marketing,
                          total: audience.addresses,
                        })}
                      </Badge>
                    ) : null}
                  </label>

                  {/* The reach of the message is never a bare number: the panel
                  names the users that the message cannot reach, so an
                  administrator never reads a smaller number as a lost contact. */}
                  {audience ? (
                    <div className='text-muted-foreground bg-muted/40 space-y-1 rounded-lg border px-3 py-2 text-[11px]'>
                      <div>
                        {t('{{total}} users in the installation.', {
                          total: audience.total,
                        })}
                      </div>
                      <div>
                        {t(
                          '{{count}} have an address and an enabled account.',
                          {
                            count: audience.addresses,
                          }
                        )}
                      </div>
                      {audience.disabled > 0 ? (
                        <div>
                          {t(
                            '{{count}} disabled, suspended, or banned accounts are skipped.',
                            {
                              count: audience.disabled,
                            }
                          )}
                        </div>
                      ) : null}
                      {audience.no_email > 0 ? (
                        <div>
                          {t('{{count}} accounts have no address.', {
                            count: audience.no_email,
                          })}
                        </div>
                      ) : null}
                      {audience.opted_out > 0 ? (
                        <div>
                          {t(
                            '{{count}} turned the announcements off in their profile.',
                            { count: audience.opted_out }
                          )}
                        </div>
                      ) : null}
                    </div>
                  ) : null}

                  {!allUsers && (
                    <div className='rounded-lg border'>
                      <div className='flex items-center gap-2 border-b p-2'>
                        <Search className='text-muted-foreground size-3.5' />
                        <Input
                          value={keyword}
                          onChange={(event) => {
                            setKeyword(event.target.value)
                            setPage(1)
                          }}
                          placeholder={t('Search by name, username or email…')}
                          className='h-8 border-0 shadow-none focus-visible:ring-0'
                        />
                      </div>
                      <div
                        ref={recipientListRef}
                        className='relative max-h-44 overflow-y-auto'
                      >
                        {searchQuery.isFetching && !searchQuery.isLoading ? (
                          <div className='absolute top-2 right-2 z-10'>
                            <Loader2 className='text-primary size-3.5 animate-spin' />
                          </div>
                        ) : null}
                        {searchQuery.isLoading && (
                          <div className='text-muted-foreground p-3 text-center text-xs'>
                            {t('Loading…')}
                          </div>
                        )}
                        {!searchQuery.isLoading && results.length === 0 && (
                          <div className='text-muted-foreground p-3 text-center text-xs'>
                            {t('No user matches the search.')}
                          </div>
                        )}
                        {!searchQuery.isLoading &&
                          results.length > 0 &&
                          results.map((user) => {
                            const checked = selected.some(
                              (item) => item.id === user.id
                            )
                            return (
                              <button
                                key={user.id}
                                type='button'
                                onClick={() => toggleRecipient(user)}
                                className={cn(
                                  'hover:bg-muted/50 flex w-full items-center gap-2 px-2 py-1.5 text-left text-xs',
                                  checked && 'bg-primary/5'
                                )}
                              >
                                <Checkbox
                                  checked={checked}
                                  className='size-3.5'
                                />
                                <span className='truncate font-medium'>
                                  {user.display_name || user.username}
                                </span>
                                <span className='text-muted-foreground truncate'>
                                  {user.email}
                                </span>
                                {!user.marketing && promotional ? (
                                  <Badge
                                    variant='outline'
                                    className='ml-auto text-[10px]'
                                  >
                                    {t('No announcements')}
                                  </Badge>
                                ) : null}
                              </button>
                            )
                          })}
                      </div>
                      <div className='text-muted-foreground flex items-center justify-between border-t px-2 py-1 text-[11px]'>
                        <span>
                          {t('{{count}} selected', { count: selected.length })}
                        </span>
                        <div className='flex items-center gap-1'>
                          <Button
                            type='button'
                            variant='ghost'
                            size='sm'
                            className='h-6 px-2 text-[11px]'
                            disabled={page <= 1}
                            onClick={() =>
                              setPage((current) => Math.max(1, current - 1))
                            }
                          >
                            {t('Previous')}
                          </Button>
                          <span>{page}</span>
                          <Button
                            type='button'
                            variant='ghost'
                            size='sm'
                            className='h-6 px-2 text-[11px]'
                            disabled={
                              (searchQuery.data?.data?.count ?? 0) < PAGE_SIZE
                            }
                            onClick={() => setPage((current) => current + 1)}
                          >
                            {t('Next')}
                          </Button>
                        </div>
                      </div>
                    </div>
                  )}

                  {selected.length > 0 && !allUsers ? (
                    <div className='flex flex-wrap gap-1'>
                      {selected.slice(0, 12).map((user) => (
                        <Badge
                          key={user.id}
                          variant='secondary'
                          className='gap-1 text-[10px]'
                        >
                          {user.display_name || user.username}
                          <button
                            type='button'
                            onClick={() => toggleRecipient(user)}
                            aria-label={t('Remove')}
                          >
                            <X className='size-3' />
                          </button>
                        </Badge>
                      ))}
                      {selected.length > 12 ? (
                        <Badge variant='outline' className='text-[10px]'>
                          +{selected.length - 12}
                        </Badge>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              )}

              {/* Subject and body */}
              <div className='space-y-1.5'>
                <Label htmlFor='mail-subject'>{t('Subject')}</Label>
                <Input
                  id='mail-subject'
                  value={subject}
                  maxLength={255}
                  onChange={(event) => setSubject(event.target.value)}
                  placeholder={t('A subject that tells what the message is')}
                />
                <p className='text-muted-foreground text-[11px]'>
                  {t(
                    'Placeholders: {username} username, {user_id} user ID, {email} email address, {display_name} display name. They are replaced separately for every recipient.'
                  )}
                </p>
              </div>

              <div className='space-y-1.5'>
                <div className='flex items-center justify-between'>
                  <Label htmlFor='mail-content'>{t('Message')}</Label>
                  <div className='flex items-center gap-3'>
                    <input
                      ref={imageInputRef}
                      type='file'
                      accept='image/png,image/jpeg,image/webp,image/gif'
                      className='hidden'
                      onChange={(event) => {
                        const file = event.target.files?.[0]
                        if (file) void insertMailImage(file)
                        event.target.value = ''
                      }}
                    />
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      className='h-7 gap-1.5 px-2.5 text-xs'
                      disabled={uploadingImage}
                      onClick={() => imageInputRef.current?.click()}
                    >
                      {uploadingImage ? (
                        <Loader2 className='size-3.5 animate-spin' />
                      ) : (
                        <ImagePlus className='size-3.5' />
                      )}
                      {t('Insert image')}
                    </Button>
                    <Button
                      type='button'
                      variant='outline'
                      size='sm'
                      className='h-7 gap-1.5 px-2.5 text-xs'
                      onClick={() => setPreviewMode((prev) => !prev)}
                    >
                      <Eye className='size-3.5' />
                      {previewMode ? t('Edit') : t('Preview')}
                    </Button>
                    <label className='flex cursor-pointer items-center gap-2 text-xs select-none'>
                      <Switch
                        checked={isHtml}
                        onCheckedChange={(value: boolean) => setIsHtml(value)}
                      />
                      {t('This is HTML')}
                    </label>
                  </div>
                </div>

                {previewMode ? (
                  <div className='bg-muted/20 max-h-[300px] min-h-[160px] overflow-auto rounded-md border p-3'>
                    {isHtml ? (
                      <div
                        className='prose dark:prose-invert max-w-none text-xs break-words'
                        dangerouslySetInnerHTML={{
                          __html:
                            content ||
                            `<p class="text-muted-foreground italic">${t('Empty message')}</p>`,
                        }}
                      />
                    ) : (
                      <pre className='text-foreground font-sans text-xs break-words whitespace-pre-wrap'>
                        {content || (
                          <span className='text-muted-foreground italic'>
                            {t('Empty message')}
                          </span>
                        )}
                      </pre>
                    )}
                  </div>
                ) : (
                  <Textarea
                    id='mail-content'
                    value={content}
                    onChange={(event) => setContent(event.target.value)}
                    rows={8}
                    className='font-mono text-xs'
                    placeholder={
                      isHtml
                        ? '<p>Hello <b>world</b></p>'
                        : t('Write the text of the message…')
                    }
                  />
                )}
                <p className='text-muted-foreground text-[11px]'>
                  {isHtml
                    ? t(
                        'The message is sent directly as raw HTML without any outer wrappers.'
                      )
                    : t(
                        'The message is sent directly as plain text without any outer box or system frame.'
                      )}
                </p>
              </div>

              {/* Advanced options */}
              <div className='rounded-lg border'>
                <button
                  type='button'
                  className='flex w-full items-center justify-between px-3 py-2 text-sm font-medium'
                  onClick={() => setAdvancedOpen((value) => !value)}
                >
                  <span className='flex items-center gap-2'>
                    <ShieldCheck className='size-4' />
                    {t('Advanced options')}
                  </span>
                  <ChevronDown
                    className={cn(
                      'size-4 transition-transform',
                      advancedOpen && 'rotate-180'
                    )}
                  />
                </button>
                {advancedOpen && (
                  <div className='space-y-3 border-t px-3 py-3'>
                    <label className='flex items-start justify-between gap-3'>
                      <span className='space-y-0.5'>
                        <span className='block text-sm font-medium'>
                          {t('Is this a promotional message?')}
                        </span>
                        <span className='text-muted-foreground block text-xs'>
                          {t(
                            'The message carries the unsubscribe headers (RFC 8058) and it is sent only to the users that accept the announcements of the site.'
                          )}
                        </span>
                      </span>
                      <Switch
                        checked={promotional}
                        onCheckedChange={(value: boolean) =>
                          setPromotional(value)
                        }
                      />
                    </label>

                    {promotional ? (
                      <div className='rounded-md bg-emerald-500/10 p-2 text-xs text-emerald-700 dark:text-emerald-400'>
                        {t(
                          '{{count}} users accept the announcements and will receive this message.',
                          { count: recipientCount }
                        )}
                      </div>
                    ) : null}
                  </div>
                )}
              </div>
            </div>

            <DialogFooter className='mt-2 shrink-0 gap-2 border-t pt-3'>
              {!directRecipient && (
                <Button
                  type='button'
                  variant='outline'
                  disabled={sending}
                  onClick={() => void send(true)}
                >
                  {t('Send a test to me')}
                </Button>
              )}
              <Button
                type='button'
                disabled={sending || recipientCount === 0}
                onClick={() => void send(false)}
              >
                {sending ? (
                  <Loader2 className='size-4 animate-spin' />
                ) : (
                  <Send className='size-4' />
                )}
                {t('Send')}
              </Button>
            </DialogFooter>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
