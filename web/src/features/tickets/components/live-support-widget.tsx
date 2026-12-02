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
import {
  AlertCircle,
  Download,
  Headphones,
  Loader2,
  MessageCircle,
  Paperclip,
  PlusCircle,
  Send,
  Star,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Markdown } from '@/components/ui/markdown'
import { Textarea } from '@/components/ui/textarea'
import { InlineCaptchaChallenge } from '@/features/auth/components/captcha-dialog'
import { useCaptcha } from '@/features/auth/hooks/use-captcha'
import { getLocalizedServerErrorMessage } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  addGuestTicketMessage,
  addTicketMessage,
  connectHumanSupport,
  connectHumanSupportGuest,
  createGuestTicket,
  createTicket,
  downloadGuestTicketTranscript,
  getGuestTicket,
  getTicketConfig,
  getTicketDetail,
  getUserTickets,
  rateGuestTicket,
  rateTicket,
  uploadGuestTicketMedia,
  uploadTicketMedia,
} from '../api'
import {
  classifyLocalFile,
  TICKET_MAX_MESSAGE_BYTES,
  TicketAttachmentPreviewBar,
  TicketMessageAttachments,
  type PendingTicketFile,
} from './ticket-attachments'

const DISMISS_KEY = 'live_support_dismissed_until'
const GUEST_SESSION_KEY = 'guest_ticket_session'

const stripThinkTags = (text: string) =>
  text
    .replace(/<think>[\s\S]*?<\/think>/gi, '')
    .replace(/<think>[\s\S]*$/gi, '')
    .trim()

function isSafeButtonUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  if (trimmed.startsWith('/') && !trimmed.startsWith('//')) return true
  try {
    const parsed = new URL(trimmed)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

const MessageContent = ({
  content,
  attachments,
  isAdmin,
}: {
  content: string
  attachments?: string
  isAdmin?: boolean
}) => {
  const withoutThink = stripThinkTags(content || '')
  const buttonRegex = /BUTTON\[(.*?)\]\((.*?)\)/g
  const match = buttonRegex.exec(withoutThink)
  let cleanContent = withoutThink
  let btnText = ''
  let btnUrl = ''
  if (match) {
    cleanContent = withoutThink.replace(buttonRegex, '')
    btnText = match[1]
    btnUrl = isSafeButtonUrl(match[2]) ? match[2].trim() : ''
  }
  const normalized = cleanContent.replace(/\s+$/, '').trim()
  return (
    <div className='flex w-full flex-col gap-1.5'>
      {normalized && (
        <div
          className={`prose max-w-none break-words text-xs leading-relaxed [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 [&_p]:my-1 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0 [&_ul]:my-1 [&_ol]:my-1 [&_pre]:my-1.5 ${
            !isAdmin
              ? 'prose-invert prose-p:text-primary-foreground prose-a:text-primary-foreground prose-strong:text-primary-foreground'
              : 'prose-sm dark:prose-invert'
          }`}
        >
          <Markdown breaks content={normalized} />
        </div>
      )}
      <TicketMessageAttachments rawAttachments={attachments} compact />
      {btnUrl && (
        <Button
          size='sm'
          className='mt-1 w-full bg-blue-600 text-white hover:bg-blue-700'
          onClick={() => {
            window.location.href = btnUrl
          }}
        >
          {btnText}
        </Button>
      )}
    </div>
  )
}

export function LiveSupportWidget() {
  const { t } = useTranslation()
  const { auth } = useAuthStore()
  const { isCaptchaEnabled, providers: captchaProviders } = useCaptcha()
  const [open, setOpen] = useState(false)
  const [quickMessage, setQuickMessage] = useState('')
  const [pendingUserFiles, setPendingUserFiles] = useState<PendingTicketFile[]>([])
  const [pendingGuestFiles, setPendingGuestFiles] = useState<PendingTicketFile[]>([])
  const [sending, setSending] = useState(false)
  const [widgetError, setWidgetError] = useState<string | null>(null)
  const [guestCaptchaToken, setGuestCaptchaToken] = useState('')
  const [guestCaptchaProvider, setGuestCaptchaProvider] = useState('')
  const [guestCaptchaReset, setGuestCaptchaReset] = useState(0)
  const [csatHover, setCsatHover] = useState(0)
  const [csatRating, setCsatRating] = useState(0)
  const [csatSaving, setCsatSaving] = useState(false)
  const [lastLiveTicketId, setLastLiveTicketId] = useState<number | null>(null)
  const [dismissedClosedTicketId, setDismissedClosedTicketId] = useState<number | null>(null)
  const [optimisticUserMsgs, setOptimisticUserMsgs] = useState<
    Array<{ id: string; content: string; attachments?: string }>
  >([])
  const [optimisticGuestMsgs, setOptimisticGuestMsgs] = useState<
    Array<{ id: string; content: string; attachments?: string }>
  >([])
  const userFileInputRef = useRef<HTMLInputElement>(null)
  const guestFileInputRef = useRef<HTMLInputElement>(null)

  const handleGuestCaptchaChange = useCallback((tok: string, prov: string) => {
    setGuestCaptchaToken(tok)
    setGuestCaptchaProvider(prov)
  }, [])

  const resolveSupportError = (errOrRes: unknown, fallbackKey: string): string => {
    const localized = getLocalizedServerErrorMessage(errOrRes, t)
    if (localized) return localized
    const rawMsg =
      (errOrRes as any)?.response?.data?.message ||
      (errOrRes as any)?.message
    if (
      typeof rawMsg === 'string' &&
      rawMsg.trim() &&
      !/^Request failed with status code \d+/i.test(rawMsg.trim())
    ) {
      return t(rawMsg.trim())
    }
    return t(fallbackKey)
  }

  // 24h dismiss state
  const [isDismissed, setIsDismissed] = useState(() => {
    try {
      const until = localStorage.getItem(DISMISS_KEY)
      return until ? Date.now() < parseInt(until, 10) : false
    } catch {
      return false
    }
  })

  // Guest support state
  const [guestSession, setGuestSession] = useState<string>(() => {
    try {
      return localStorage.getItem(GUEST_SESSION_KEY) || ''
    } catch {
      return ''
    }
  })
  const [guestContact, setGuestContact] = useState('')
  const [guestMessage, setGuestMessage] = useState('')
  const [guestReply, setGuestReply] = useState('')

  // Listen to open-live-support event
  useEffect(() => {
    const handleOpen = () => {
      setIsDismissed(false)
      setOpen(true)
    }
    window.addEventListener('open-live-support', handleOpen)
    return () => window.removeEventListener('open-live-support', handleOpen)
  }, [])

  const { data: configResp } = useQuery({
    queryKey: ['ticket-config'],
    queryFn: getTicketConfig,
    staleTime: 60 * 1000,
    retry: false,
  })

  const isEnabled = Boolean(
    configResp?.data?.enabled && configResp?.data?.live_support_enabled
  )

  const { data: userTicketsResp, refetch: refetchTickets } = useQuery({
    queryKey: ['user-live-support-tickets'],
    queryFn: () => getUserTickets({ page: 1, pageSize: 20, liveSupport: true }),
    enabled: Boolean(isEnabled && auth.user && open),
    refetchInterval: open && Boolean(auth.user) ? 4000 : false,
    retry: false,
  })
  const activeLiveTicket = userTicketsResp?.data?.items?.find(
    (ticket) => ticket.status !== 'closed'
  )
  const latestUnratedClosedTicket = !activeLiveTicket
    ? userTicketsResp?.data?.items?.find(
        (ticket) =>
          ticket.status === 'closed' &&
          !ticket.rating &&
          ticket.id !== dismissedClosedTicketId
      )
    : undefined

  useEffect(() => {
    if (activeLiveTicket?.id) {
      setLastLiveTicketId(activeLiveTicket.id)
      setCsatRating(0)
    }
  }, [activeLiveTicket?.id])

  const effectiveLiveTicketId =
    activeLiveTicket?.id ??
    (lastLiveTicketId && lastLiveTicketId !== dismissedClosedTicketId
      ? lastLiveTicketId
      : latestUnratedClosedTicket?.id)

  const {
    data: liveTicketDetail,
    isLoading: loadingLiveTicket,
    refetch: refetchLiveTicketDetail,
  } = useQuery({
    queryKey: ['live-support-detail', effectiveLiveTicketId],
    queryFn: () => getTicketDetail(effectiveLiveTicketId!, { silent: true }),
    enabled: Boolean(isEnabled && auth.user && open && effectiveLiveTicketId),
    refetchInterval: (query) => {
      if (!open || !effectiveLiveTicketId) return false
      if (query.state.data?.data?.ticket?.status === 'closed') return false
      return query.state.data?.data?.is_typing ? 1500 : 3000
    },
    retry: false,
  })

  // Guest ticket query (never fires global toast; auto-resets if admin deleted ticket)
  const {
    data: guestTicketResp,
    refetch: refetchGuestTicket,
    isLoading: loadingGuestTicket,
    error: guestTicketError,
  } = useQuery({
    queryKey: ['guest-ticket', guestSession],
    queryFn: () => getGuestTicket(guestSession),
    enabled: Boolean(isEnabled && !auth.user && open && guestSession),
    refetchInterval: (query) => {
      if (!open || !guestSession || query.state.error) return false
      return query.state.data?.data?.is_typing ? 1500 : 4000
    },
    retry: false,
  })

  // If guest session ticket was deleted on server (404 / Ticket not found), reset session silently inside chat box
  useEffect(() => {
    if (!guestSession) return
    const status = (guestTicketError as any)?.response?.status
    const msg =
      (guestTicketError as any)?.response?.data?.message ||
      (guestTicketResp && !guestTicketResp.success ? guestTicketResp.message : '')
    if (status === 404 || String(msg).toLowerCase().includes('not found')) {
      try {
        localStorage.removeItem(GUEST_SESSION_KEY)
      } catch {}
      setGuestSession('')
      setWidgetError(
        t('Previous support conversation ended or was removed. You can start a new chat below.')
      )
    }
  }, [guestTicketError, guestTicketResp, guestSession, t])

  const [connectingHuman, setConnectingHuman] = useState(false)
  const guestMessagesEndRef = useRef<HTMLDivElement>(null)
  const userMessagesEndRef = useRef<HTMLDivElement>(null)
  const guestIsTyping = Boolean(guestTicketResp?.data?.is_typing)
  const guestToolActivity = guestTicketResp?.data?.tool_activity || ''
  const userIsTyping = Boolean(liveTicketDetail?.data?.is_typing)
  const userToolActivity = liveTicketDetail?.data?.tool_activity || ''

  useEffect(() => {
    if (open) {
      guestMessagesEndRef.current?.scrollIntoView({ behavior: 'smooth' })
    }
  }, [open, guestTicketResp?.data?.messages?.length, guestIsTyping, guestToolActivity])

  useEffect(() => {
    if (open) {
      userMessagesEndRef.current?.scrollIntoView({ behavior: 'smooth' })
    }
  }, [open, liveTicketDetail?.data?.messages?.length, userIsTyping, userToolActivity])

  if (!isEnabled) {
    return null
  }

  const appendFiles = (
    fileList: FileList | null,
    current: PendingTicketFile[],
    setter: React.Dispatch<React.SetStateAction<PendingTicketFile[]>>
  ) => {
    if (!fileList || fileList.length === 0) return
    setWidgetError(null)
    let total = current.reduce((sum, f) => sum + f.file.size, 0)
    const added: PendingTicketFile[] = []
    for (const file of Array.from(fileList)) {
      const kind = classifyLocalFile(file)
      if (kind !== 'image' && kind !== 'video') {
        setWidgetError(t('Only image and video files are allowed in live support'))
        continue
      }
      if (total + file.size > TICKET_MAX_MESSAGE_BYTES) {
        setWidgetError(t('Total attachment size per message cannot exceed 100 MB'))
        break
      }
      total += file.size
      const previewUrl =
        kind === 'image' || kind === 'video' ? URL.createObjectURL(file) : undefined
      added.push({
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        file,
        kind,
        previewUrl,
      })
    }
    if (added.length > 0) {
      setter((prev) => [...prev, ...added])
    }
  }

  const removeFileFrom = (
    id: string,
    setter: React.Dispatch<React.SetStateAction<PendingTicketFile[]>>
  ) => {
    setter((prev) => {
      const target = prev.find((f) => f.id === id)
      if (target?.previewUrl) URL.revokeObjectURL(target.previewUrl)
      return prev.filter((f) => f.id !== id)
    })
  }

  const clearFiles = (
    setter: React.Dispatch<React.SetStateAction<PendingTicketFile[]>>,
    revoke = true
  ) => {
    setter((prev) => {
      if (revoke) {
        prev.forEach((f) => {
          if (f.previewUrl) URL.revokeObjectURL(f.previewUrl)
        })
      }
      return []
    })
  }

  const handleDismiss = (e: React.MouseEvent) => {
    e.stopPropagation()
    const until = Date.now() + 24 * 60 * 60 * 1000
    try {
      localStorage.setItem(DISMISS_KEY, until.toString())
    } catch {}
    setIsDismissed(true)
    setOpen(false)
  }

  const handleConnectHuman = async (ticketId?: number, guestKey?: string) => {
    setWidgetError(null)
    try {
      setConnectingHuman(true)
      const res = guestKey
        ? await connectHumanSupportGuest(guestKey)
        : typeof ticketId === 'number' && Number.isFinite(ticketId) && ticketId > 0
          ? await connectHumanSupport(ticketId, { silent: true })
          : { success: false, message: 'Invalid ticket ID' }

      if (res.success) {
        await Promise.all([refetchTickets(), refetchGuestTicket()])
      } else {
        setWidgetError(
          resolveSupportError(res, 'Failed to connect to human support')
        )
      }
    } catch (err) {
      setWidgetError(
        resolveSupportError(err, 'Failed to connect to human support')
      )
    } finally {
      setConnectingHuman(false)
    }
  }

  const handleSendQuickMessage = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!quickMessage.trim() && pendingUserFiles.length === 0) return
    if (!auth.user) return

    const textToSend = quickMessage.trim()
    const filesToSend = [...pendingUserFiles]
    const optimisticId = `opt-u-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    const localPreviewAttachments =
      filesToSend.length > 0
        ? JSON.stringify(
            filesToSend.map((f) => ({
              id: f.id,
              filename: f.file.name,
              url: f.previewUrl || '#',
              mime_type: f.file.type || 'application/octet-stream',
              size: f.file.size,
              kind: f.kind,
            }))
          )
        : undefined

    // Immediately show the message in the chat bubble without waiting for server round-trip
    setOptimisticUserMsgs((prev) => [
      ...prev,
      { id: optimisticId, content: textToSend, attachments: localPreviewAttachments },
    ])
    setQuickMessage('')
    clearFiles(setPendingUserFiles, false)
    setWidgetError(null)

    try {
      setSending(true)
      let targetTicketId = activeLiveTicket?.id
      if (!targetTicketId) {
        const hasFiles = filesToSend.length > 0
        const created = await createTicket(
          {
            title: 'Live Support',
            category: 'technical',
            priority: 'normal',
            content: hasFiles ? '' : textToSend || t('Attachment'),
            live_support: true,
            defer_ai: hasFiles,
          } as any,
          { silent: true }
        )
        if (!created.success || !created.data) {
          setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
          setQuickMessage(textToSend)
          setWidgetError(resolveSupportError(created, 'Failed to send message'))
          return
        }
        targetTicketId = created.data.id
        if (hasFiles && targetTicketId) {
          const upRes = await uploadTicketMedia(
            targetTicketId,
            filesToSend.map((f) => f.file),
            { silent: true }
          )
          if (upRes.success && upRes.data) {
            await addTicketMessage(
              targetTicketId,
              textToSend,
              JSON.stringify(upRes.data),
              { silent: true }
            )
          } else {
            await addTicketMessage(
              targetTicketId,
              textToSend || t('Attachment'),
              '',
              { silent: true }
            )
            setWidgetError(
              resolveSupportError(upRes, 'Failed to upload attachments')
            )
          }
        }
        await refetchTickets()
        await refetchLiveTicketDetail()
        setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
        return
      }

      let attachmentsJSON = ''
      if (filesToSend.length > 0) {
        const upRes = await uploadTicketMedia(
          targetTicketId,
          filesToSend.map((f) => f.file),
          { silent: true }
        )
        if (!upRes.success || !upRes.data) {
          setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
          setWidgetError(
            resolveSupportError(upRes, 'Failed to upload attachments')
          )
          return
        }
        attachmentsJSON = JSON.stringify(upRes.data)
      }

      const res = await addTicketMessage(
        targetTicketId,
        textToSend,
        attachmentsJSON,
        { silent: true }
      )
      if (res.success) {
        await Promise.all([refetchLiveTicketDetail(), refetchTickets()])
        setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
      } else {
        setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
        setQuickMessage(textToSend)
        setWidgetError(resolveSupportError(res, 'Failed to send message'))
      }
    } catch (err) {
      setOptimisticUserMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
      setQuickMessage(textToSend)
      setWidgetError(resolveSupportError(err, 'Failed to send message'))
    } finally {
      setSending(false)
    }
  }

  const handleGuestSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setWidgetError(null)
    if (!guestContact.trim() || !guestMessage.trim()) {
      setWidgetError(t('Please enter your contact information and message'))
      return
    }
    if (isCaptchaEnabled && !guestCaptchaToken) {
      setWidgetError(t('Please complete the human verification below'))
      return
    }

    try {
      setSending(true)
      const res = await createGuestTicket({
        contact: guestContact.trim(),
        content: guestMessage.trim(),
        turnstile: guestCaptchaToken || undefined,
        captcha_provider: guestCaptchaProvider || undefined,
      })
      if (res.success && res.data) {
        const sessionKey = res.data.guest_session_key || ''
        setGuestSession(sessionKey)
        try {
          localStorage.setItem(GUEST_SESSION_KEY, sessionKey)
        } catch {}
        setGuestMessage('')
        setGuestCaptchaToken('')
        setGuestCaptchaProvider('')
      } else {
        setGuestCaptchaReset((n) => n + 1)
        setWidgetError(
          resolveSupportError(res, 'Failed to create support request')
        )
      }
    } catch (err) {
      setGuestCaptchaReset((n) => n + 1)
      setWidgetError(
        resolveSupportError(err, 'Failed to create support request')
      )
    } finally {
      setSending(false)
    }
  }

  const handleGuestReply = async (e: React.FormEvent) => {
    e.preventDefault()
    if ((!guestReply.trim() && pendingGuestFiles.length === 0) || !guestSession)
      return

    const textToSend = guestReply.trim()
    const filesToSend = [...pendingGuestFiles]
    const optimisticId = `opt-g-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
    const localPreviewAttachments =
      filesToSend.length > 0
        ? JSON.stringify(
            filesToSend.map((f) => ({
              id: f.id,
              filename: f.file.name,
              url: f.previewUrl || '#',
              mime_type: f.file.type || 'application/octet-stream',
              size: f.file.size,
              kind: f.kind,
            }))
          )
        : undefined

    // Immediately show guest reply in the chat bubble (0 ms latency)
    setOptimisticGuestMsgs((prev) => [
      ...prev,
      { id: optimisticId, content: textToSend, attachments: localPreviewAttachments },
    ])
    setGuestReply('')
    clearFiles(setPendingGuestFiles, false)
    setWidgetError(null)

    try {
      setSending(true)
      let attachmentsJSON = ''
      if (filesToSend.length > 0) {
        const upRes = await uploadGuestTicketMedia(
          guestSession,
          filesToSend.map((f) => f.file)
        )
        if (!upRes.success || !upRes.data) {
          setOptimisticGuestMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
          setWidgetError(
            resolveSupportError(upRes, 'Failed to upload attachments')
          )
          return
        }
        attachmentsJSON = JSON.stringify(upRes.data)
      }

      const res = await addGuestTicketMessage(
        guestSession,
        textToSend,
        attachmentsJSON
      )
      if (res.success) {
        await refetchGuestTicket()
        setOptimisticGuestMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
      } else {
        setOptimisticGuestMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
        setGuestReply(textToSend)
        setWidgetError(resolveSupportError(res, 'Failed to send reply'))
      }
    } catch (err) {
      setOptimisticGuestMsgs((prev) => prev.filter((m) => m.id !== optimisticId))
      setGuestReply(textToSend)
      setWidgetError(resolveSupportError(err, 'Failed to send reply'))
    } finally {
      setSending(false)
    }
  }

  const handleNewGuestChat = () => {
    try {
      localStorage.removeItem(GUEST_SESSION_KEY)
    } catch {}
    setWidgetError(null)
    setGuestSession('')
    setGuestContact('')
    setGuestMessage('')
    clearFiles(setPendingGuestFiles)
  }

  const handleDownloadTranscript = async () => {
    if (!guestSession) return
    setWidgetError(null)
    try {
      await downloadGuestTicketTranscript(guestSession)
    } catch (err) {
      setWidgetError(resolveSupportError(err, 'Failed to download transcript'))
    }
  }

  if (isDismissed && !open) {
    return null
  }

  const resolvedUserTicketId =
    liveTicketDetail?.data?.ticket?.id ?? activeLiveTicket?.id

  return (
    <div className='fixed right-4 bottom-4 z-50 max-w-[calc(100vw-2rem)] sm:right-5 sm:bottom-5'>
      {open ? (
        <Card className='border-border/80 bg-card animate-in fade-in zoom-in-95 flex w-[calc(100vw-2rem)] max-w-[390px] flex-col gap-0 overflow-hidden rounded-2xl border py-0 shadow-xl duration-150 sm:w-[390px]'>
          {/* Widget Header */}
          <CardHeader className='bg-card flex flex-row items-center justify-between space-y-0 border-b px-4 py-3.5'>
            <div className='flex items-center gap-2.5'>
              <div className='bg-primary/10 text-primary relative flex h-9 w-9 items-center justify-center rounded-full'>
                <Headphones className='h-4 w-4' />
                <span className='ring-card absolute right-0 bottom-0 h-2.5 w-2.5 rounded-full bg-emerald-500 ring-2' />
              </div>
              <div>
                <h3 className='text-foreground text-sm leading-tight font-semibold'>
                  {t('Live Support')}
                </h3>
                <span className='text-muted-foreground mt-0.5 inline-block text-xs'>
                  {t('Online · How can we help?')}
                </span>
              </div>
            </div>

            <div className='flex items-center gap-1'>
              <Button
                variant='ghost'
                size='icon'
                className='text-muted-foreground hover:text-foreground h-8 w-8 rounded-full'
                onClick={() => setOpen(false)}
              >
                <X className='h-4 w-4' />
              </Button>
            </div>
          </CardHeader>

          {/* Inline Error Banner inside Live Support Chat Box */}
          {widgetError && (
            <div className='border-destructive/30 bg-destructive/10 text-destructive flex items-start justify-between gap-2 border-b px-3.5 py-2 text-xs'>
              <div className='flex items-start gap-2'>
                <AlertCircle className='mt-0.5 h-3.5 w-3.5 shrink-0' />
                <span className='leading-snug'>{widgetError}</span>
              </div>
              <button
                type='button'
                aria-label={t('Close')}
                className='hover:opacity-80 shrink-0'
                onClick={() => setWidgetError(null)}
              >
                <X className='h-3.5 w-3.5' />
              </button>
            </div>
          )}

          {/* Widget Body */}
          <CardContent className='bg-muted/20 max-h-[380px] space-y-3 overflow-y-auto p-4 text-sm'>
            {!auth.user ? (
              // Guest Mode View
              guestSession && guestTicketResp?.data ? (
                <div className='space-y-3'>
                  <div className='flex items-center justify-between border-b pb-2 text-xs'>
                    <div>
                      <span className='text-foreground font-semibold'>
                        #{guestTicketResp.data.ticket.id} -{' '}
                        {guestTicketResp.data.ticket.title}
                      </span>
                      <p className='text-muted-foreground mt-0.5 text-[10px]'>
                        {guestTicketResp.data.ticket.guest_contact}
                      </p>
                    </div>
                    <div className='flex items-center gap-1'>
                      <Button
                        variant='ghost'
                        size='icon'
                        className='h-7 w-7'
                        title={t('Download Transcript')}
                        onClick={handleDownloadTranscript}
                      >
                        <Download className='h-3.5 w-3.5' />
                      </Button>
                      <Button
                        variant='ghost'
                        size='icon'
                        className='h-7 w-7'
                        title={t('New Chat')}
                        onClick={handleNewGuestChat}
                      >
                        <PlusCircle className='h-3.5 w-3.5' />
                      </Button>
                    </div>
                  </div>

                  {/* Messages */}
                  <div className='max-h-[280px] space-y-2.5 overflow-y-auto pr-1'>
                    {guestTicketResp.data.messages.map((m) => (
                      <div
                        key={m.id}
                        className={`max-w-[88%] rounded-xl px-3 py-2 text-xs shadow-xs ${
                          m.is_admin
                            ? 'bg-muted/80 mr-auto rounded-bl-xs border'
                            : 'bg-primary text-primary-foreground ml-auto rounded-br-xs'
                        }`}
                      >
                        <div className='mb-0.5 text-[10px] font-semibold opacity-75'>
                          {m.is_admin ? t('Support Agent') : t('You')}
                        </div>
                        <MessageContent
                          content={m.content}
                          attachments={m.attachments}
                          isAdmin={m.is_admin}
                        />
                      </div>
                    ))}
                    {optimisticGuestMsgs.map((m) => (
                      <div
                        key={m.id}
                        className='bg-primary/90 text-primary-foreground ml-auto max-w-[88%] rounded-xl rounded-br-xs px-3 py-2 text-xs shadow-xs'
                      >
                        <div className='mb-0.5 text-[10px] font-semibold opacity-75'>
                          {t('You')}
                        </div>
                        <MessageContent
                          content={m.content}
                          attachments={m.attachments}
                          isAdmin={false}
                        />
                      </div>
                    ))}
                    {guestIsTyping && (
                      <div className='bg-muted text-muted-foreground mr-auto flex max-w-[85%] items-center gap-2 rounded-2xl rounded-bl-sm px-3 py-2 text-xs'>
                        <Loader2 className='h-3.5 w-3.5 shrink-0 animate-spin' />
                        <span>
                          {guestToolActivity
                            ? t(guestToolActivity)
                            : t('Support is typing...')}
                        </span>
                      </div>
                    )}
                    <div ref={guestMessagesEndRef} />
                  </div>
                  {guestTicketResp?.data?.ticket?.is_claimed &&
                    !guestTicketResp?.data?.ticket?.human_connected && (
                      <div className='text-foreground my-2 flex flex-col gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs'>
                        <div className='flex items-center gap-2 font-medium text-amber-700 dark:text-amber-400'>
                          <Headphones className='h-4 w-4 shrink-0' />
                          <span>{t('Support representative is ready!')}</span>
                        </div>
                        <p className='text-muted-foreground text-[11px]'>
                          {t(
                            'A representative has joined this ticket. You can switch to human support or continue with AI.'
                          )}
                        </p>
                        <Button
                          size='sm'
                          className='w-full bg-emerald-600 font-medium text-white hover:bg-emerald-700'
                          onClick={() =>
                            handleConnectHuman(
                              guestTicketResp.data.ticket.id,
                              guestSession
                            )
                          }
                          disabled={connectingHuman}
                        >
                          {connectingHuman && (
                            <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                          )}
                          {t('Connect to Human Support')}
                        </Button>
                      </div>
                    )}
                </div>
              ) : loadingGuestTicket ? (
                <div className='flex items-center justify-center py-8'>
                  <Loader2 className='text-muted-foreground h-6 w-6 animate-spin' />
                </div>
              ) : (
                // Guest Creation Form
                <form onSubmit={handleGuestSubmit} className='space-y-3 py-1'>
                  <div className='bg-muted/50 text-muted-foreground rounded-lg border p-2.5 text-xs'>
                    {t(
                      'Welcome! Leave your email or phone number and our team will get back to you.'
                    )}
                  </div>
                  <div className='space-y-1.5'>
                    <label className='text-foreground text-xs font-medium'>
                      {t('Email or Phone')} *
                    </label>
                    <Input
                      placeholder={t('e.g. user@example.com or +905...')}
                      value={guestContact}
                      onChange={(e) => setGuestContact(e.target.value)}
                      required
                      className='h-8 text-xs'
                    />
                  </div>
                  <div className='space-y-1.5'>
                    <label className='text-foreground text-xs font-medium'>
                      {t('How can we help?')} *
                    </label>
                    <Textarea
                      placeholder={t('Describe your question or issue...')}
                      value={guestMessage}
                      onChange={(e) => setGuestMessage(e.target.value)}
                      required
                      rows={3}
                      className='resize-none text-xs'
                    />
                  </div>
                  {isCaptchaEnabled && captchaProviders.length > 0 && (
                    <InlineCaptchaChallenge
                      providers={captchaProviders}
                      resetCounter={guestCaptchaReset}
                      onChange={handleGuestCaptchaChange}
                    />
                  )}
                  <Button
                    type='submit'
                    size='sm'
                    className='w-full'
                    disabled={sending || (isCaptchaEnabled && !guestCaptchaToken)}
                  >
                    {sending ? (
                      <Loader2 className='mr-2 h-4 w-4 animate-spin' />
                    ) : (
                      <Send className='mr-2 h-3.5 w-3.5' />
                    )}
                    {t('Start Conversation')}
                  </Button>
                </form>
              )
            ) : (
              // Authenticated User View
              <>
                {effectiveLiveTicketId ? (
                  <div className='space-y-2'>
                    <div className='text-muted-foreground border-b pb-2 text-[11px]'>
                      {t('Live Support')} · #{effectiveLiveTicketId}
                    </div>
                    <div className='max-h-[280px] space-y-2.5 overflow-y-auto pr-1'>
                      {loadingLiveTicket ? (
                        <div className='flex justify-center py-4'>
                          <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
                        </div>
                      ) : (
                        liveTicketDetail?.data?.messages?.map((message) => (
                          <div
                            key={message.id}
                            className={`max-w-[88%] rounded-xl px-3 py-2 text-xs shadow-xs ${
                              message.is_admin
                                ? 'bg-muted/80 mr-auto rounded-bl-xs border'
                                : 'bg-primary text-primary-foreground ml-auto rounded-br-xs'
                            }`}
                          >
                            <div className='mb-0.5 text-[10px] font-semibold opacity-75'>
                              {message.is_admin ? t('Support Agent') : t('You')}
                            </div>
                            <MessageContent
                              content={message.content}
                              attachments={message.attachments}
                              isAdmin={message.is_admin}
                            />
                          </div>
                        ))
                      )}
                      {optimisticUserMsgs.map((message) => (
                        <div
                          key={message.id}
                          className='bg-primary/90 text-primary-foreground ml-auto max-w-[88%] rounded-xl rounded-br-xs px-3 py-2 text-xs shadow-xs'
                        >
                          <div className='mb-0.5 text-[10px] font-semibold opacity-75'>
                            {t('You')}
                          </div>
                          <MessageContent
                            content={message.content}
                            attachments={message.attachments}
                            isAdmin={false}
                          />
                        </div>
                      ))}
                      {userIsTyping && (
                        <div className='bg-muted text-muted-foreground mr-auto flex max-w-[85%] items-center gap-2 rounded-2xl rounded-bl-sm px-3 py-2 text-xs'>
                          <Loader2 className='h-3.5 w-3.5 shrink-0 animate-spin' />
                          <span>
                            {userToolActivity
                              ? t(userToolActivity)
                              : t('Support is typing...')}
                          </span>
                        </div>
                      )}
                      <div ref={userMessagesEndRef} />
                    </div>
                    {liveTicketDetail?.data?.ticket?.is_claimed &&
                      !liveTicketDetail?.data?.ticket?.human_connected && (
                        <div className='text-foreground my-2 flex flex-col gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs'>
                          <div className='flex items-center gap-2 font-medium text-amber-700 dark:text-amber-400'>
                            <Headphones className='h-4 w-4 shrink-0' />
                            <span>{t('Support representative is ready!')}</span>
                          </div>
                          <p className='text-muted-foreground text-[11px]'>
                            {t(
                              'A representative has joined this ticket. You can switch to human support or continue with AI.'
                            )}
                          </p>
                          <Button
                            size='sm'
                            className='w-full bg-emerald-600 font-medium text-white hover:bg-emerald-700'
                            onClick={() => handleConnectHuman(resolvedUserTicketId)}
                            disabled={connectingHuman}
                          >
                            {connectingHuman && (
                              <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                            )}
                            {t('Connect to Human Support')}
                          </Button>
                        </div>
                      )}
                  </div>
                ) : (
                  <div className='bg-muted/50 text-muted-foreground rounded-lg border p-3 text-xs'>
                    {t(
                      'Welcome! Have a question or facing an issue? Send a message below and our support team will respond quickly.'
                    )}
                  </div>
                )}
              </>
            )}
          </CardContent>

          {/* Footer Input Area with Attachment Preview Directly Above Input */}
          {!auth.user && guestSession && guestTicketResp?.data ? (
            guestTicketResp.data.ticket?.status === 'closed' ? (
              <CardFooter className='bg-card flex flex-col items-center gap-2 border-t p-3 text-center'>
                <p className='text-xs font-medium text-foreground'>
                  {t('This support ticket has been closed.')}
                </p>
                {(csatRating || guestTicketResp.data.ticket?.rating || 0) > 0 ? (
                  <div className='flex items-center gap-1 text-xs text-amber-500'>
                    {[1, 2, 3, 4, 5].map((s) => (
                      <Star
                        key={s}
                        className={
                          s <= (csatRating || guestTicketResp.data?.ticket?.rating || 0)
                            ? 'h-4 w-4 fill-amber-500 text-amber-500'
                            : 'h-4 w-4 text-muted-foreground/30'
                        }
                      />
                    ))}
                    <span className='ms-1 text-muted-foreground'>
                      {t('Thank you for your feedback!')}
                    </span>
                  </div>
                ) : (
                  <div className='flex flex-col items-center gap-1'>
                    <span className='text-[11px] text-muted-foreground'>
                      {t('Rate your support experience (optional)')}
                    </span>
                    <div className='flex items-center gap-1'>
                      {[1, 2, 3, 4, 5].map((s) => (
                        <button
                          key={s}
                          type='button'
                          disabled={csatSaving}
                          onMouseEnter={() => setCsatHover(s)}
                          onMouseLeave={() => setCsatHover(0)}
                          onClick={async () => {
                            setCsatSaving(true)
                            try {
                              const r = await rateGuestTicket(guestSession, s)
                              if (r.success) setCsatRating(s)
                            } finally {
                              setCsatSaving(false)
                            }
                          }}
                          className='p-0.5 transition-transform hover:scale-110'
                          aria-label={`${s} / 5`}
                        >
                          <Star
                            className={
                              s <= (csatHover || csatRating)
                                ? 'h-5 w-5 fill-amber-500 text-amber-500'
                                : 'h-5 w-5 text-muted-foreground/40'
                            }
                          />
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='mt-1 h-7 text-xs'
                  onClick={() => {
                    setGuestSession('')
                    try {
                      localStorage.removeItem(GUEST_SESSION_KEY)
                    } catch {}
                    setCsatRating(0)
                  }}
                >
                  {t('Start New Conversation')}
                </Button>
              </CardFooter>
            ) : (
            <CardFooter className='bg-card flex flex-col items-stretch border-t p-3'>
              <TicketAttachmentPreviewBar
                files={pendingGuestFiles}
                onRemove={(id) => removeFileFrom(id, setPendingGuestFiles)}
                compact
              />
              <form
                onSubmit={handleGuestReply}
                className='flex w-full items-center gap-1.5'
              >
                <input
                  ref={guestFileInputRef}
                  type='file'
                  accept='image/*,video/*'
                  multiple
                  className='hidden'
                  onChange={(e) => {
                    appendFiles(e.target.files, pendingGuestFiles, setPendingGuestFiles)
                    e.target.value = ''
                  }}
                />
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='h-9 w-9 shrink-0'
                  title={t('Attach Files')}
                  disabled={sending}
                  onClick={() => guestFileInputRef.current?.click()}
                >
                  <Paperclip className='h-4 w-4' />
                </Button>
                <Input
                  placeholder={t('Type a reply...')}
                  value={guestReply}
                  onChange={(e) => setGuestReply(e.target.value)}
                  disabled={sending}
                  className='h-9 text-xs'
                />
                <Button
                  type='submit'
                  size='icon'
                  className='h-9 w-9 shrink-0'
                  disabled={
                    sending ||
                    (!guestReply.trim() && pendingGuestFiles.length === 0)
                  }
                >
                  {sending ? (
                    <Loader2 className='h-4 w-4 animate-spin' />
                  ) : (
                    <Send className='h-4 w-4' />
                  )}
                </Button>
              </form>
            </CardFooter>
            )
          ) : auth.user ? (
            liveTicketDetail?.data?.ticket?.status === 'closed' ? (
              <CardFooter className='bg-card flex flex-col items-center gap-2 border-t p-3 text-center'>
                <p className='text-xs font-medium text-foreground'>
                  {t('This support ticket has been closed.')}
                </p>
                {(csatRating || liveTicketDetail.data.ticket?.rating || 0) > 0 ? (
                  <div className='flex items-center gap-1 text-xs text-amber-500'>
                    {[1, 2, 3, 4, 5].map((s) => (
                      <Star
                        key={s}
                        className={
                          s <= (csatRating || liveTicketDetail.data?.ticket?.rating || 0)
                            ? 'h-4 w-4 fill-amber-500 text-amber-500'
                            : 'h-4 w-4 text-muted-foreground/30'
                        }
                      />
                    ))}
                    <span className='ms-1 text-muted-foreground'>
                      {t('Thank you for your feedback!')}
                    </span>
                  </div>
                ) : (
                  <div className='flex flex-col items-center gap-1'>
                    <span className='text-[11px] text-muted-foreground'>
                      {t('Rate your support experience (optional)')}
                    </span>
                    <div className='flex items-center gap-1'>
                      {[1, 2, 3, 4, 5].map((s) => (
                        <button
                          key={s}
                          type='button'
                          disabled={csatSaving}
                          onMouseEnter={() => setCsatHover(s)}
                          onMouseLeave={() => setCsatHover(0)}
                          onClick={async () => {
                            const tid = liveTicketDetail.data?.ticket?.id
                            if (!tid) return
                            setCsatSaving(true)
                            try {
                              const r = await rateTicket(tid, s)
                              if (r.success) setCsatRating(s)
                            } finally {
                              setCsatSaving(false)
                            }
                          }}
                          className='p-0.5 transition-transform hover:scale-110'
                          aria-label={`${s} / 5`}
                        >
                          <Star
                            className={
                              s <= (csatHover || csatRating)
                                ? 'h-5 w-5 fill-amber-500 text-amber-500'
                                : 'h-5 w-5 text-muted-foreground/40'
                            }
                          />
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='mt-1 h-7 text-xs'
                  onClick={() => {
                    const closedId = liveTicketDetail.data?.ticket?.id
                    if (closedId) setDismissedClosedTicketId(closedId)
                    setLastLiveTicketId(null)
                    setCsatRating(0)
                  }}
                >
                  {t('Start New Conversation')}
                </Button>
              </CardFooter>
            ) : (
            <CardFooter className='bg-card flex flex-col items-stretch border-t p-3'>
              <TicketAttachmentPreviewBar
                files={pendingUserFiles}
                onRemove={(id) => removeFileFrom(id, setPendingUserFiles)}
                compact
              />
              <form
                onSubmit={handleSendQuickMessage}
                className='flex w-full items-center gap-1.5'
              >
                <input
                  ref={userFileInputRef}
                  type='file'
                  accept='image/*,video/*'
                  multiple
                  className='hidden'
                  onChange={(e) => {
                    appendFiles(e.target.files, pendingUserFiles, setPendingUserFiles)
                    e.target.value = ''
                  }}
                />
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='h-9 w-9 shrink-0'
                  title={t('Attach Files')}
                  disabled={sending}
                  onClick={() => userFileInputRef.current?.click()}
                >
                  <Paperclip className='h-4 w-4' />
                </Button>
                <Input
                  placeholder={t('Type a message to support...')}
                  value={quickMessage}
                  onChange={(e) => setQuickMessage(e.target.value)}
                  disabled={sending}
                  className='h-9 text-xs'
                />
                <Button
                  type='submit'
                  size='icon'
                  className='h-9 w-9 shrink-0'
                  disabled={
                    sending ||
                    (!quickMessage.trim() && pendingUserFiles.length === 0)
                  }
                >
                  {sending ? (
                    <Loader2 className='h-4 w-4 animate-spin' />
                  ) : (
                    <Send className='h-4 w-4' />
                  )}
                </Button>
              </form>
            </CardFooter>
            )
          ) : null}
        </Card>
      ) : (
        <div className='relative inline-block'>
          <button
            type='button'
            aria-label={t('Dismiss live support')}
            onClick={handleDismiss}
            title={t('Hide for 24 hours')}
            className='bg-muted-foreground/90 hover:bg-destructive absolute -top-1.5 -left-1.5 z-10 flex h-5 w-5 items-center justify-center rounded-full text-white shadow-md transition-colors'
          >
            <X className='h-3 w-3 stroke-[2.5]' />
          </button>

          <Button
            onClick={() => setOpen(true)}
            size='icon'
            aria-label={t('Live Support')}
            title={t('Live Support')}
            className='bg-primary text-primary-foreground flex h-12 w-12 items-center justify-center rounded-full p-0 shadow-lg transition-all hover:shadow-xl'
          >
            <MessageCircle className='h-5 w-5' />
          </Button>
        </div>
      )}
    </div>
  )
}
