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
import dayjs from 'dayjs'
import {
  ArrowLeft,
  CheckCircle2,
  Download,
  Headphones,
  Info,
  Loader2,
  Paperclip,
  Send,
  ShieldCheck,
  Star,
  User,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Textarea } from '@/components/ui/textarea'
import { useAuthStore } from '@/stores/auth-store'

import {
  addTicketMessage,
  adminAddTicketMessage,
  adminSetTicketTyping,
  claimTicket,
  closeTicket,
  connectHumanSupport,
  downloadTicketTranscript,
  getTicketDetail,
  rateTicket,
  setTicketPresence,
  uploadTicketMedia,
} from '../api'
import {
  classifyLocalFile,
  TICKET_MAX_MESSAGE_BYTES,
} from '../lib/attachment-files'
import { buildTicketPresenceAttachments } from '../lib/presence-attachments'
import { renderTicketTemplate } from '../lib/template-placeholders'
import type {
  Ticket,
  TicketMessage,
  TicketPresence,
  TicketPresenceAttachment,
} from '../types'
import {
  TicketAttachmentPreviewBar,
  TicketMessageAttachments,
  type PendingTicketFile,
} from './ticket-attachments'
import {
  TicketCategoryBadge,
  TicketPriorityBadge,
  TicketStatusBadge,
} from './ticket-badges'
import { TicketTemplatesPopover } from './ticket-templates-popover'

interface TicketDetailViewProps {
  ticketId: number
  onBack: () => void
  isAdminView?: boolean
}

export function TicketDetailView({
  ticketId,
  onBack,
  isAdminView = false,
}: TicketDetailViewProps) {
  const { t } = useTranslation()
  const { auth } = useAuthStore()
  const [ticket, setTicket] = useState<Ticket | null>(null)
  const [messages, setMessages] = useState<TicketMessage[]>([])
  const [loading, setLoading] = useState(true)
  const [replyText, setReplyText] = useState('')
  const [pendingFiles, setPendingFiles] = useState<PendingTicketFile[]>([])
  const [presenceAttachments, setPresenceAttachments] = useState<
    TicketPresenceAttachment[]
  >([])
  const [sending, setSending] = useState(false)
  const [csatHover, setCsatHover] = useState(0)
  const [csatSaving, setCsatSaving] = useState(false)
  const [closing, setClosing] = useState(false)
  const [viewers, setViewers] = useState<
    Array<{ user_id: number; username: string }>
  >([])
  const [supportTyping, setSupportTyping] = useState(false)
  const [supportActivity, setSupportActivity] = useState('')
  const [userPresence, setUserPresence] = useState<TicketPresence | null>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const messagesEndRef = useRef<HTMLDivElement>(null)
  const messagesContainerRef = useRef<HTMLDivElement>(null)
  const wsRef = useRef<WebSocket | null>(null)
  const lastTypingSentRef = useRef(0)
  const typingTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const replyTextRef = useRef('')
  const presenceSentAtRef = useRef(0)
  const presenceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const userTypingResetRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  // Build compact thumbnails for pending draft attachments so admins can see
  // what the visitor is about to send, before the message is submitted.
  useEffect(() => {
    if (isAdminView || pendingFiles.length === 0) {
      setPresenceAttachments([])
      return
    }
    let cancelled = false
    void buildTicketPresenceAttachments(pendingFiles)
      .then((items) => {
        if (!cancelled) setPresenceAttachments(items)
      })
      .catch(() => {
        if (!cancelled) setPresenceAttachments([])
      })
    return () => {
      cancelled = true
    }
  }, [isAdminView, pendingFiles])

  const sendUserPresence = useCallback(
    (draft: string, isTyping: boolean) => {
      if (isAdminView || !ticketId) return
      const page =
        typeof window !== 'undefined'
          ? `${window.location.pathname}${window.location.search}`.slice(0, 300)
          : ''
      presenceSentAtRef.current = Date.now()
      void setTicketPresence(ticketId, {
        page,
        widget_open: false,
        draft: draft.slice(0, 500),
        attachments: presenceAttachments,
        attachments_count: presenceAttachments.length || pendingFiles.length,
        is_typing:
          isTyping || pendingFiles.length > 0 || presenceAttachments.length > 0,
      }).catch(() => {})
    },
    [isAdminView, ticketId, pendingFiles.length, presenceAttachments]
  )

  useEffect(() => {
    if (isAdminView || !ticketId || presenceAttachments.length === 0) return
    sendUserPresence(replyTextRef.current, false)
  }, [isAdminView, ticketId, presenceAttachments, sendUserPresence])

  const fetchDetail = useCallback(
    async (opts?: { silent?: boolean }) => {
      const silent = Boolean(opts?.silent)
      try {
        if (!silent) setLoading(true)
        const res = await getTicketDetail(ticketId, { silent })
        if (res.success && res.data) {
          setTicket(res.data.ticket)
          setMessages(res.data.messages || [])
          setSupportTyping(Boolean(res.data.is_typing))
          setSupportActivity(res.data.tool_activity || '')
          setUserPresence(res.data.user_presence ?? null)
        } else if (!silent) {
          toast.error(res.message || t('Failed to load ticket details'))
        }
      } catch {
        if (!silent) toast.error(t('Failed to load ticket details'))
      } finally {
        if (!silent) setLoading(false)
      }
    },
    [ticketId, t]
  )

  useEffect(() => {
    void fetchDetail()
  }, [fetchDetail])

  // Real-time polling fallback so admins viewing unclaimed live-support tickets
  // always see user messages and AI replies immediately even if WS is interrupted.
  useEffect(() => {
    if (!ticketId || ticket?.status === 'closed') return
    const timer = setInterval(() => {
      if (
        typeof document !== 'undefined' &&
        document.visibilityState === 'hidden'
      ) {
        return
      }
      void fetchDetail({ silent: true })
    }, 3000)
    return () => clearInterval(timer)
  }, [fetchDetail, ticket?.status, ticketId])

  const lastMessageId = messages.at(-1)?.id
  useEffect(() => {
    const container = messagesContainerRef.current
    if (!container) return
    const distanceFromBottom =
      container.scrollHeight - container.scrollTop - container.clientHeight
    // Admins reading older posts must not be dragged back to the newest
    // message on every 3s poll. Only follow when the reader is already near
    // the bottom, or when the chat is first opened.
    if (!isAdminView || distanceFromBottom < 160) {
      messagesEndRef.current?.scrollIntoView({
        behavior: isAdminView ? 'auto' : 'smooth',
        block: 'end',
      })
    }
  }, [isAdminView, lastMessageId])

  useEffect(() => {
    return () => {
      pendingFiles.forEach((f) => {
        if (f.previewUrl) URL.revokeObjectURL(f.previewUrl)
      })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // WebSocket for real-time live support chat with auto-reconnect
  useEffect(() => {
    let unmounted = false
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null
    let reconnectDelay = 2000

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const host = window.location.host
    const token = auth.accessToken || auth.session?.sid || ''
    const wsUrl = `${protocol}//${host}/api/ticket/ws?ticket_id=${ticketId}&token=${encodeURIComponent(token)}`

    const connect = () => {
      if (unmounted) return
      const ws = new WebSocket(wsUrl)
      wsRef.current = ws

      ws.onopen = () => {
        reconnectDelay = 2000
        ws.send(JSON.stringify({ type: 'subscribe', ticket_id: ticketId }))
      }

      ws.onmessage = (event) => {
        try {
          const payload = JSON.parse(event.data)
          if (payload.type === 'new_message' && payload.data) {
            const newMsg = payload.data as TicketMessage
            setMessages((prev) => {
              if (prev.some((m) => m.id === newMsg.id)) return prev
              return [...prev, newMsg]
            })
            if (newMsg.is_admin) {
              setTicket((prev) =>
                prev ? { ...prev, status: 'answered' } : prev
              )
            } else {
              setTicket((prev) => (prev ? { ...prev, status: 'open' } : prev))
            }
          } else if (
            payload.type === 'status_changed' &&
            payload.data?.status
          ) {
            setTicket((prev) =>
              prev ? { ...prev, status: payload.data.status } : prev
            )
          } else if (payload.type === 'viewers') {
            const list = Array.isArray(payload.data?.viewers)
              ? payload.data.viewers
              : []
            setViewers(list)
          } else if (payload.type === 'user_presence' && payload.data) {
            setUserPresence(payload.data as TicketPresence)
          } else if (payload.type === 'typing' && payload.data) {
            if (!isAdminView) {
              setSupportTyping(Boolean(payload.data.is_typing))
              setSupportActivity(payload.data.tool_activity || '')
            }
          }
        } catch {
          /* parse error */
        }
      }

      ws.onclose = () => {
        if (!unmounted) {
          reconnectTimer = setTimeout(() => {
            reconnectDelay = Math.min(reconnectDelay * 1.5, 15000)
            connect()
          }, reconnectDelay)
        }
      }

      ws.onerror = () => {
        ws.close()
      }
    }

    connect()

    return () => {
      unmounted = true
      if (reconnectTimer) clearTimeout(reconnectTimer)
      if (wsRef.current) {
        wsRef.current.close()
        wsRef.current = null
      }
    }
  }, [ticketId, auth.accessToken, auth.session?.sid, isAdminView])

  useEffect(() => {
    if (isAdminView || !ticketId || ticket?.status === 'closed') return
    sendUserPresence(replyTextRef.current, false)
    const timer = setInterval(() => {
      if (
        typeof document !== 'undefined' &&
        document.visibilityState === 'hidden'
      ) {
        return
      }
      sendUserPresence(replyTextRef.current, false)
    }, 4000)
    return () => clearInterval(timer)
  }, [isAdminView, ticketId, ticket?.status, sendUserPresence])

  useEffect(() => {
    return () => {
      if (presenceTimerRef.current) clearTimeout(presenceTimerRef.current)
      if (userTypingResetRef.current) clearTimeout(userTypingResetRef.current)
    }
  }, [])

  const handleReplyChange = (value: string) => {
    setReplyText(value)
    replyTextRef.current = value
    if (!isAdminView) {
      const now = Date.now()
      const sendNow = () => {
        presenceTimerRef.current = null
        sendUserPresence(value, value.trim().length > 0)
      }
      if (presenceTimerRef.current) clearTimeout(presenceTimerRef.current)
      const wait = Math.max(0, 800 - (now - presenceSentAtRef.current))
      if (wait === 0) {
        sendNow()
      } else {
        presenceTimerRef.current = setTimeout(sendNow, wait)
      }
      if (userTypingResetRef.current) clearTimeout(userTypingResetRef.current)
      if (value.trim()) {
        userTypingResetRef.current = setTimeout(() => {
          sendUserPresence(replyTextRef.current, false)
        }, 3500)
      }
      return
    }
    if (!ticketId) return
    const now = Date.now()
    if (value.trim()) {
      if (now - lastTypingSentRef.current > 3000) {
        lastTypingSentRef.current = now
        void adminSetTicketTyping(ticketId, true)
      }
      if (typingTimeoutRef.current) clearTimeout(typingTimeoutRef.current)
      typingTimeoutRef.current = setTimeout(() => {
        lastTypingSentRef.current = 0
        void adminSetTicketTyping(ticketId, false)
      }, 4000)
    } else {
      if (typingTimeoutRef.current) clearTimeout(typingTimeoutRef.current)
      lastTypingSentRef.current = 0
      void adminSetTicketTyping(ticketId, false)
    }
  }

  const handleFilesSelected = (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return
    const existingTotal = pendingFiles.reduce((acc, f) => acc + f.file.size, 0)
    let nextTotal = existingTotal
    const added: PendingTicketFile[] = []
    for (const file of fileList) {
      const kind = classifyLocalFile(file)
      if (ticket?.is_live_support && kind !== 'image' && kind !== 'video') {
        toast.error(t('Only image and video files are allowed in live support'))
        continue
      }
      if (nextTotal + file.size > TICKET_MAX_MESSAGE_BYTES) {
        toast.error(t('Total attachment size per message cannot exceed 100 MB'))
        break
      }
      nextTotal += file.size
      const previewUrl =
        kind === 'image' || kind === 'video'
          ? URL.createObjectURL(file)
          : undefined
      added.push({
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        file,
        kind,
        previewUrl,
      })
    }
    if (added.length > 0) {
      setPendingFiles((prev) => [...prev, ...added])
    }
  }

  const removePendingFile = (id: string) => {
    setPendingFiles((prev) => {
      const target = prev.find((f) => f.id === id)
      if (target?.previewUrl) URL.revokeObjectURL(target.previewUrl)
      return prev.filter((f) => f.id !== id)
    })
  }

  const clearPendingFiles = () => {
    setPendingFiles((prev) => {
      prev.forEach((f) => {
        if (f.previewUrl) URL.revokeObjectURL(f.previewUrl)
      })
      return []
    })
  }

  const handleSendReply = async () => {
    if (!replyText.trim() && pendingFiles.length === 0) return
    if (isAdminView && ticketId) {
      if (typingTimeoutRef.current) clearTimeout(typingTimeoutRef.current)
      lastTypingSentRef.current = 0
      void adminSetTicketTyping(ticketId, false)
    }

    try {
      setSending(true)
      let attachmentsJSON = ''
      if (pendingFiles.length > 0) {
        const uploadRes = await uploadTicketMedia(
          ticketId,
          pendingFiles.map((p) => p.file)
        )
        if (!uploadRes.success || !uploadRes.data) {
          toast.error(uploadRes.message || t('Failed to upload attachments'))
          return
        }
        attachmentsJSON = JSON.stringify(uploadRes.data)
      }

      const res = isAdminView
        ? await adminAddTicketMessage(
            ticketId,
            replyText.trim(),
            attachmentsJSON
          )
        : await addTicketMessage(ticketId, replyText.trim(), attachmentsJSON)
      if (res.success && res.data) {
        setReplyText('')
        replyTextRef.current = ''
        clearPendingFiles()
        if (!isAdminView) sendUserPresence('', false)
        setMessages((prev) => {
          if (prev.some((m) => m.id === res.data.id)) return prev
          return [...prev, res.data]
        })
        if (isAdminView) {
          setTicket((prev) => (prev ? { ...prev, status: 'answered' } : prev))
        } else {
          setTicket((prev) => (prev ? { ...prev, status: 'open' } : prev))
        }
      } else {
        toast.error(res.message || t('Failed to send reply'))
      }
    } catch {
      toast.error(t('Failed to send reply'))
    } finally {
      setSending(false)
    }
  }

  const handleCloseTicket = async () => {
    try {
      setClosing(true)
      const res = await closeTicket(ticketId)
      if (res.success) {
        toast.success(t('Ticket marked as closed'))
        setTicket((prev) => (prev ? { ...prev, status: 'closed' } : prev))
      } else {
        toast.error(res.message || t('Failed to close ticket'))
      }
    } catch {
      toast.error(t('Failed to close ticket'))
    } finally {
      setClosing(false)
    }
  }

  if (loading) {
    return (
      <div className='flex h-64 items-center justify-center'>
        <Loader2 className='text-muted-foreground h-8 w-8 animate-spin' />
      </div>
    )
  }

  if (!ticket) {
    return (
      <div className='flex flex-col items-center justify-center gap-4 py-12'>
        <p className='text-muted-foreground'>{t('Ticket not found')}</p>
        <Button variant='outline' onClick={onBack}>
          <ArrowLeft className='mr-2 h-4 w-4' />
          {t('Go Back')}
        </Button>
      </div>
    )
  }

  const isClosed = ticket.status === 'closed'

  return (
    <div className='space-y-4'>
      {/* Header Bar */}
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div className='flex flex-wrap items-center gap-3'>
          <Button variant='ghost' size='sm' onClick={onBack}>
            <ArrowLeft className='mr-1 h-4 w-4' />
            {t('Back to list')}
          </Button>
          <h2 className='text-xl font-bold tracking-tight'>
            #{ticket.id} - {ticket.title}
          </h2>
          {!ticket.is_live_support &&
            typeof ticket.rating === 'number' &&
            ticket.rating > 0 && (
              <div
                className='inline-flex items-center gap-1 rounded-full border border-amber-500/30 bg-amber-500/10 px-2.5 py-0.5 text-xs font-semibold text-amber-600 dark:text-amber-400'
                title={t('Customer rating')}
              >
                {[1, 2, 3, 4, 5].map((star) => (
                  <Star
                    key={star}
                    className={
                      star <= (ticket.rating ?? 0)
                        ? 'h-3.5 w-3.5 fill-amber-500 text-amber-500'
                        : 'text-muted-foreground/40 h-3.5 w-3.5'
                    }
                  />
                ))}
                <span className='ms-1'>{ticket.rating}/5</span>
              </div>
            )}
        </div>

        <div className='flex flex-wrap items-center gap-2'>
          {isAdminView && ticket.user_email && (
            <span className='bg-muted text-muted-foreground inline-flex items-center rounded-md border px-2 py-0.5 text-xs'>
              {ticket.user_email}
            </span>
          )}
          {isAdminView && ticket.guest_contact && (
            <span className='bg-muted text-muted-foreground inline-flex items-center rounded-md border px-2 py-0.5 text-xs'>
              {ticket.guest_contact}
            </span>
          )}
          {isAdminView && ticket.client_ip && (
            <span className='bg-muted text-muted-foreground inline-flex items-center rounded-md border px-2 py-0.5 font-mono text-xs'>
              IP: {ticket.client_ip}
            </span>
          )}
          {isAdminView &&
            ticket.oauth_identities &&
            ticket.oauth_identities.map((identity) => (
              <span
                key={`${identity.provider}-${identity.provider_user_id}`}
                className='bg-muted text-muted-foreground inline-flex items-center rounded-md border px-2 py-0.5 text-xs'
              >
                {identity.provider}:{' '}
                <span className='ms-1 font-mono'>
                  {identity.provider_user_id}
                </span>
                {identity.username ? ` (${identity.username})` : ''}
              </span>
            ))}
          <TicketCategoryBadge category={ticket.category} />
          <TicketPriorityBadge priority={ticket.priority} />
          <TicketStatusBadge status={ticket.status} />

          <Button
            variant='outline'
            size='sm'
            title={t('Download Transcript')}
            onClick={async () => {
              try {
                await downloadTicketTranscript(ticket.id)
              } catch {
                toast.error(t('Failed to download transcript'))
              }
            }}
          >
            <Download className='mr-1.5 h-3.5 w-3.5' />
            {t('Download')}
          </Button>

          {isAdminView && ticket.is_live_support && !ticket.is_claimed && (
            <Button
              variant='outline'
              size='sm'
              className='border-blue-500/30 bg-blue-600/10 text-blue-600 hover:bg-blue-600/20'
              onClick={async () => {
                try {
                  const res = await claimTicket(ticket.id)
                  if (res.success) {
                    toast.success(t('Ticket claimed successfully'))
                    setTicket((prev) =>
                      prev ? { ...prev, is_claimed: true } : prev
                    )
                  }
                } catch {
                  toast.error(t('Failed to claim ticket'))
                }
              }}
            >
              <Headphones className='mr-1.5 h-3.5 w-3.5' />
              {t('Claim Ticket')}
            </Button>
          )}

          {!isClosed && (
            <Button
              variant='outline'
              size='sm'
              onClick={handleCloseTicket}
              disabled={closing}
            >
              {closing ? (
                <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
              ) : (
                <CheckCircle2 className='mr-1.5 h-3.5 w-3.5 text-emerald-500' />
              )}
              {t('Close Ticket')}
            </Button>
          )}
        </div>
      </div>

      {ticket.is_live_support && (isAdminView || viewers.length > 0) && (
        <div className='border-border bg-muted/20 flex flex-wrap items-center gap-2 rounded-none border px-4 py-2 text-xs'>
          <span className='text-muted-foreground font-medium'>
            {t('Officials currently viewing this ticket')}:
          </span>
          {viewers.length > 0 ? (
            viewers.map((viewer) => (
              <span
                key={viewer.user_id}
                className='inline-flex items-center gap-1 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300'
              >
                <span className='h-1.5 w-1.5 rounded-full bg-emerald-500' />
                {viewer.username || `#${viewer.user_id}`}
              </span>
            ))
          ) : (
            <span className='text-muted-foreground'>
              {t('No other official is viewing right now')}
            </span>
          )}
        </div>
      )}

      {isAdminView &&
        ticket.is_live_support &&
        (userPresence?.page ||
          userPresence?.widget_open ||
          userPresence?.is_typing ||
          (userPresence?.attachments_count ?? 0) > 0) && (
          <div className='border-border bg-muted/20 flex flex-wrap items-center gap-2 rounded-none border px-4 py-2 text-xs'>
            <span className='text-muted-foreground font-medium'>
              {t('User live status')}:
            </span>
            {userPresence?.page && (
              <span className='bg-background inline-flex max-w-full items-center gap-1 truncate rounded-md border px-2 py-0.5 font-mono'>
                {t('Viewing page')}: {userPresence.page}
              </span>
            )}
            <span className='bg-background inline-flex items-center gap-1 rounded-md border px-2 py-0.5'>
              {userPresence?.widget_open
                ? t('Live support box open')
                : t('Live support box closed')}
            </span>
            {userPresence?.is_typing && (
              <span className='inline-flex items-center gap-1 rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-emerald-700 dark:text-emerald-300'>
                <span className='h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500' />
                {t('User is typing')}
              </span>
            )}
          </div>
        )}

      {/* Info card for admin */}
      {isAdminView && ticket.user_name && (
        <div className='border-border bg-muted/30 flex items-center gap-4 rounded-none border px-4 py-2 text-sm'>
          <span className='text-muted-foreground font-medium'>
            {t('User')}:
          </span>
          <span>{ticket.user_name}</span>
          {ticket.user_email && (
            <span className='text-muted-foreground'>({ticket.user_email})</span>
          )}
          <span className='text-muted-foreground ml-auto text-xs'>
            {t('Created at')}:{' '}
            {dayjs(ticket.created_at * 1000).format('YYYY-MM-DD HH:mm')}
          </span>
        </div>
      )}

      {/* Conversation Thread */}
      <Card className='border-border flex flex-col rounded-none border shadow-sm'>
        <CardHeader className='border-border bg-muted/40 rounded-none border-b px-4 py-2.5'>
          <div className='text-muted-foreground flex items-center justify-between text-xs'>
            <span>{t('Conversation History')}</span>
            <span>
              {t('Last updated')}:{' '}
              {dayjs(ticket.last_reply_at * 1000).format('YYYY-MM-DD HH:mm')}
            </span>
          </div>
        </CardHeader>

        <CardContent
          ref={messagesContainerRef}
          className='bg-muted/10 flex min-h-[300px] flex-col space-y-4 overflow-y-auto p-4'
        >
          {!isAdminView &&
            ticket.id > 0 &&
            ticket.is_claimed &&
            !ticket.human_connected && (
              <div className='text-foreground flex items-center justify-between gap-3 rounded-none border border-amber-500/40 bg-amber-500/10 p-3 text-xs'>
                <div>
                  <span className='font-bold text-amber-800 dark:text-amber-300'>
                    {t('Support representative is ready!')}
                  </span>
                  <p className='text-muted-foreground text-[11px]'>
                    {t(
                      'Connect to human support to speak with a representative, or continue with AI.'
                    )}
                  </p>
                </div>
                <Button
                  size='sm'
                  className='shrink-0 rounded-none bg-emerald-600 font-medium text-white hover:bg-emerald-700'
                  onClick={async () => {
                    if (!Number.isFinite(ticket.id) || ticket.id <= 0) {
                      toast.error(t('Ticket not found'))
                      return
                    }
                    try {
                      const res = await connectHumanSupport(ticket.id, {
                        silent: false,
                      })
                      if (res.success) {
                        toast.success(t('Connected to human support'))
                        setTicket((prev) =>
                          prev ? { ...prev, human_connected: true } : prev
                        )
                      } else {
                        toast.error(
                          res.message || t('Failed to connect to human support')
                        )
                      }
                    } catch {
                      toast.error(t('Failed to connect to human support'))
                    }
                  }}
                >
                  {t('Connect to Human Support')}
                </Button>
              </div>
            )}

          {messages.map((msg, idx) => {
            const isStaff = msg.is_admin
            let authorLabel = msg.user_name || t('User')
            if (isStaff) {
              authorLabel = t('Support Team')
            }
            if (msg.is_admin && msg.user_id === 0) {
              authorLabel = t('Artificial intelligence')
            }
            const postNumber = idx + 1
            if (msg.is_system) {
              return (
                <div
                  key={msg.id}
                  className='text-muted-foreground flex items-center justify-center gap-2 py-1 text-center text-[11px]'
                >
                  <span className='bg-border h-px w-8' />
                  <span className='bg-muted/70 inline-flex items-center gap-1.5 rounded-full border px-3 py-1'>
                    <Info className='h-3 w-3' />
                    {t(msg.content)}
                  </span>
                  <span className='bg-border h-px w-8' />
                </div>
              )
            }
            return (
              <div
                key={msg.id}
                className='border-border bg-card overflow-hidden rounded-none border shadow-sm transition-all'
              >
                {/* Post Header Bar */}
                <div className='border-border bg-muted/50 text-muted-foreground flex items-center justify-between rounded-none border-b px-4 py-2 text-xs'>
                  <div className='flex items-center gap-2'>
                    <span className='text-foreground font-medium'>
                      {dayjs(msg.created_at * 1000).format(
                        'YYYY-MM-DD HH:mm:ss'
                      )}
                    </span>
                  </div>
                  <div className='flex items-center gap-2'>
                    <span className='text-muted-foreground font-mono font-semibold'>
                      #{postNumber}
                    </span>
                  </div>
                </div>

                {/* Post Body with Author Sidebar */}
                <div className='flex flex-col sm:flex-row'>
                  {/* Left: Author Block */}
                  <div className='border-border bg-muted/20 flex shrink-0 items-center justify-between gap-3 rounded-none border-b p-4 text-center sm:w-44 sm:flex-col sm:items-center sm:justify-start sm:border-r sm:border-b-0'>
                    <Avatar className='border-border h-12 w-12 rounded-none border shadow-sm'>
                      <AvatarFallback
                        className={
                          isStaff
                            ? 'rounded-none bg-slate-700 text-base font-bold text-white dark:bg-slate-800 dark:text-slate-100'
                            : 'bg-muted-foreground/10 text-foreground rounded-none text-base font-bold'
                        }
                      >
                        {isStaff ? (
                          <ShieldCheck className='h-6 w-6' />
                        ) : (
                          <User className='h-6 w-6' />
                        )}
                      </AvatarFallback>
                    </Avatar>
                    <div className='flex min-w-0 flex-col items-center gap-1'>
                      <span className='text-foreground max-w-[150px] truncate text-sm font-bold'>
                        {authorLabel}
                      </span>
                      {isStaff ? (
                        <span className='inline-flex items-center gap-1 rounded-none border border-slate-300 bg-slate-100 px-2 py-0.5 text-[10px] font-bold tracking-wider text-slate-800 uppercase dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200'>
                          {msg.is_admin && msg.user_id === 0
                            ? t('Artificial intelligence')
                            : t('Staff Member')}
                        </span>
                      ) : (
                        <span className='bg-muted text-muted-foreground border-border inline-flex items-center rounded-none border px-2 py-0.5 text-[10px] font-medium'>
                          {t('Member')}
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Right: Message Content + Media Attachments */}
                  <div className='flex min-w-0 flex-1 flex-col justify-between p-5'>
                    {msg.content && (
                      <div className='text-foreground text-sm leading-relaxed whitespace-pre-wrap select-text'>
                        {msg.content}
                      </div>
                    )}
                    <TicketMessageAttachments
                      rawAttachments={msg.attachments}
                    />
                  </div>
                </div>
              </div>
            )
          })}
          {!isAdminView && supportTyping && (
            <div className='bg-muted text-muted-foreground mr-auto flex items-center gap-2 rounded-md px-3 py-2 text-xs'>
              <Loader2 className='h-3.5 w-3.5 shrink-0 animate-spin' />
              <span>
                {supportActivity
                  ? t(supportActivity)
                  : t('Support is typing...')}
              </span>
            </div>
          )}
          <div ref={messagesEndRef} />
        </CardContent>

        {/* Reply Area */}
        <div className='bg-card border-t p-4'>
          {isClosed && !isAdminView ? (
            <div className='text-muted-foreground space-y-3 rounded-md border border-dashed p-4 text-center text-sm'>
              <p>
                {t(
                  'This ticket is closed. To ask more questions, please create a new ticket.'
                )}
              </p>
              {!ticket.is_live_support && (
                <div className='flex min-h-14 flex-wrap items-center justify-center gap-2'>
                  <div className='flex h-6 items-center justify-center gap-1'>
                    {[1, 2, 3, 4, 5].map((s) => (
                      <button
                        key={s}
                        type='button'
                        disabled={csatSaving || (ticket.rating ?? 0) > 0}
                        onMouseEnter={() => setCsatHover(s)}
                        onMouseLeave={() => setCsatHover(0)}
                        onClick={async () => {
                          if ((ticket.rating ?? 0) > 0) return
                          setCsatSaving(true)
                          try {
                            const r = await rateTicket(ticket.id, s)
                            if (r.success) {
                              setTicket((prev) =>
                                prev ? { ...prev, rating: s } : prev
                              )
                              toast.success(t('Thank you for your feedback!'))
                            }
                          } finally {
                            setCsatSaving(false)
                          }
                        }}
                        className='p-0.5 transition-transform hover:scale-110 disabled:cursor-default'
                        aria-label={`${s} / 5`}
                      >
                        <Star
                          className={
                            s <= (csatHover || (ticket.rating ?? 0))
                              ? 'h-5 w-5 fill-amber-500 text-amber-500'
                              : 'text-muted-foreground/40 h-5 w-5'
                          }
                        />
                      </button>
                    ))}
                  </div>
                  <span className='text-muted-foreground h-4 text-xs'>
                    {(ticket.rating ?? 0) > 0
                      ? t('Thank you for your feedback!')
                      : t('Rate your support experience (optional)')}
                  </span>
                </div>
              )}
            </div>
          ) : (
            <div className='space-y-2.5'>
              {isAdminView &&
                ticket?.is_live_support &&
                (userPresence?.draft?.trim() ||
                  (userPresence?.attachments_count ?? 0) > 0 ||
                  (userPresence?.attachments?.length ?? 0) > 0) && (
                  <div
                    role='status'
                    aria-label={t('Draft message (not sent yet)')}
                    className='border-primary/30 bg-primary/5 space-y-1.5 rounded-lg border-2 border-dashed p-3'
                  >
                    <div className='text-primary flex flex-wrap items-center gap-2 text-[11px] font-semibold'>
                      <span className='bg-primary/10 rounded px-1.5 py-0.5'>
                        {t('Draft message (not sent yet)')}
                      </span>
                      {(userPresence?.attachments_count ?? 0) > 0 && (
                        <span className='bg-background text-foreground inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-medium'>
                          <Paperclip className='h-3 w-3' aria-hidden='true' />
                          {t('{{count}} attachment(s)', {
                            count: userPresence?.attachments_count ?? 0,
                          })}
                        </span>
                      )}
                    </div>
                    {(userPresence?.attachments?.length ?? 0) > 0 && (
                      <div className='flex flex-wrap gap-1.5'>
                        {userPresence?.attachments?.map((attachment) => (
                          <span
                            key={`${attachment.name ?? 'attachment'}:${attachment.size ?? 0}:${attachment.preview?.slice(-24) ?? ''}`}
                            className='bg-background inline-flex max-w-[220px] items-center gap-1.5 rounded border p-1 text-[11px]'
                          >
                            {attachment.preview ? (
                              <img
                                src={attachment.preview}
                                alt={attachment.name ?? ''}
                                className='h-10 w-10 shrink-0 rounded object-cover'
                              />
                            ) : (
                              <Paperclip
                                className='text-muted-foreground h-4 w-4 shrink-0'
                                aria-hidden='true'
                              />
                            )}
                            <span className='min-w-0'>
                              <span className='block truncate font-medium'>
                                {attachment.name || t('Attachment')}
                              </span>
                              {attachment.kind && (
                                <span className='text-muted-foreground block text-[10px] uppercase'>
                                  {attachment.kind}
                                </span>
                              )}
                            </span>
                          </span>
                        ))}
                      </div>
                    )}
                    <div className='text-foreground text-sm leading-relaxed break-words whitespace-pre-wrap'>
                      {userPresence?.draft?.trim()
                        ? userPresence.draft
                        : t('No text yet')}
                    </div>
                  </div>
                )}
              {/* Pending Attachment Preview Directly Above Textarea */}
              <TicketAttachmentPreviewBar
                files={pendingFiles}
                onRemove={removePendingFile}
              />

              <Textarea
                placeholder={
                  isAdminView
                    ? t('Write your response to the user...')
                    : t('Type your reply here...')
                }
                value={replyText}
                onChange={(e) => handleReplyChange(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                    e.preventDefault()
                    void handleSendReply()
                  }
                }}
                rows={3}
                disabled={sending}
              />
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='flex items-center gap-2'>
                  <input
                    ref={fileInputRef}
                    type='file'
                    accept={
                      ticket?.is_live_support ? 'image/*,video/*' : undefined
                    }
                    multiple
                    className='hidden'
                    onChange={(e) => {
                      handleFilesSelected(e.target.files)
                      e.target.value = ''
                    }}
                  />
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    disabled={sending}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <Paperclip className='mr-1.5 h-3.5 w-3.5' />
                    {t('Attach Files')}
                  </Button>
                  <span className='text-muted-foreground hidden text-xs sm:inline'>
                    {t('Press Ctrl + Enter to send')} · {t('Max 100 MB')}
                  </span>
                </div>
                <div className='flex items-center gap-2'>
                  {isAdminView && (
                    <TicketTemplatesPopover
                      onSelectTemplate={(tplContent) => {
                        const rendered = renderTicketTemplate(tplContent, {
                          username: ticket?.user_name,
                          userId: ticket?.user_id,
                          email: ticket?.user_email,
                          ticketId: ticket?.id,
                        })
                        handleReplyChange(
                          replyText.trim()
                            ? `${replyText.trimEnd()}\n${rendered}`
                            : rendered
                        )
                      }}
                    />
                  )}
                  <Button
                    onClick={handleSendReply}
                    disabled={
                      sending ||
                      (!replyText.trim() && pendingFiles.length === 0)
                    }
                    size='sm'
                  >
                    {sending ? (
                      <Loader2 className='mr-1.5 h-3.5 w-3.5 animate-spin' />
                    ) : (
                      <Send className='mr-1.5 h-3.5 w-3.5' />
                    )}
                    {t('Send Reply')}
                  </Button>
                </div>
              </div>
            </div>
          )}
        </div>
      </Card>
    </div>
  )
}
