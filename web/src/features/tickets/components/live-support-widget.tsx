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
  PlusCircle,
  Send,
  X,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Markdown } from '@/components/ui/markdown'
import { Textarea } from '@/components/ui/textarea'
import { getServerErrorMessageKey } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  addGuestTicketMessage,
  addTicketMessage,
  connectHumanSupport,
  createGuestTicket,
  createTicket,
  downloadGuestTicketTranscript,
  getGuestTicket,
  getTicketConfig,
  getTicketDetail,
  getUserTickets,
} from '../api'

const DISMISS_KEY = 'live_support_dismissed_until'
const GUEST_SESSION_KEY = 'guest_ticket_session'

const stripThinkTags = (text: string) =>
  text
    .replace(/<think>[\s\S]*?<\/think>/gi, '')
    .replace(/<think>[\s\S]*$/gi, '')
    .trim()

const MessageContent = ({
  content,
  isAdmin,
}: {
  content: string
  isAdmin?: boolean
}) => {
  const withoutThink = stripThinkTags(content)
  const buttonRegex = /BUTTON\[(.*?)\]\((.*?)\)/g
  const match = buttonRegex.exec(withoutThink)
  let cleanContent = withoutThink
  let btnText = ''
  let btnUrl = ''
  if (match) {
    cleanContent = withoutThink.replace(buttonRegex, '')
    btnText = match[1]
    btnUrl = match[2]
  }
  const normalized = cleanContent.replace(/\s+$/, '').trim()
  return (
    <div className='flex w-full flex-col gap-1.5'>
      <div
        className={`prose max-w-none break-words text-xs leading-relaxed [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 [&_p]:my-1 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0 [&_ul]:my-1 [&_ol]:my-1 [&_pre]:my-1.5 ${
          !isAdmin
            ? 'prose-invert prose-p:text-primary-foreground prose-a:text-primary-foreground prose-strong:text-primary-foreground'
            : 'prose-sm dark:prose-invert'
        }`}
      >
        <Markdown breaks content={normalized} />
      </div>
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
  const [open, setOpen] = useState(false)
  const [quickMessage, setQuickMessage] = useState('')
  const [sending, setSending] = useState(false)
  const [widgetError, setWidgetError] = useState<string | null>(null)

  const resolveSupportError = (errOrRes: unknown, fallbackKey: string): string => {
    const codeKey = getServerErrorMessageKey(errOrRes)
    if (codeKey) return t(codeKey)
    const rawMsg =
      (errOrRes as any)?.response?.data?.message ||
      (errOrRes as any)?.message
    if (typeof rawMsg === 'string' && rawMsg.trim()) {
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
  })

  const isEnabled = Boolean(
    configResp?.data?.enabled && configResp?.data?.live_support_enabled
  )

  const { data: userTicketsResp, refetch: refetchTickets } = useQuery({
    queryKey: ['user-live-support-tickets'],
    queryFn: () => getUserTickets({ page: 1, pageSize: 20, liveSupport: true }),
    enabled: Boolean(isEnabled && auth.user && open),
    refetchInterval: open && Boolean(auth.user) ? 4000 : false,
  })
  const activeLiveTicket = userTicketsResp?.data?.items?.find(
    (ticket) => ticket.status !== 'closed'
  )
  const { data: liveTicketDetail, isLoading: loadingLiveTicket } = useQuery({
    queryKey: ['live-support-detail', activeLiveTicket?.id],
    queryFn: () => getTicketDetail(activeLiveTicket!.id),
    enabled: Boolean(isEnabled && auth.user && open && activeLiveTicket),
    refetchInterval: (query) => {
      if (!open || !activeLiveTicket) return false
      return query.state.data?.data?.is_typing ? 1500 : 3000
    },
  })

  // Guest ticket query
  const {
    data: guestTicketResp,
    refetch: refetchGuestTicket,
    isLoading: loadingGuestTicket,
  } = useQuery({
    queryKey: ['guest-ticket', guestSession],
    queryFn: () => getGuestTicket(guestSession),
    enabled: Boolean(isEnabled && !auth.user && open && guestSession),
    refetchInterval: (query) => {
      if (!open || !guestSession) return false
      return query.state.data?.data?.is_typing ? 1500 : 4000
    },
  })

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

  const handleDismiss = (e: React.MouseEvent) => {
    e.stopPropagation()
    const until = Date.now() + 24 * 60 * 60 * 1000
    try {
      localStorage.setItem(DISMISS_KEY, until.toString())
    } catch {}
    setIsDismissed(true)
    setOpen(false)
    toast.info(t('Live support widget dismissed for 24 hours'))
  }

  const handleConnectHuman = async (ticketId: number) => {
    setWidgetError(null)
    try {
      setConnectingHuman(true)
      const res = await connectHumanSupport(ticketId)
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
    if (!quickMessage.trim()) return
    if (!auth.user) return

    setWidgetError(null)
    try {
      setSending(true)
      const res = activeLiveTicket
        ? await addTicketMessage(activeLiveTicket.id, quickMessage.trim())
        : await createTicket({
            title: 'Live Support',
            category: 'technical',
            priority: 'normal',
            content: quickMessage.trim(),
            live_support: true,
          } as any)

      if (res.success) {
        setQuickMessage('')
        await refetchTickets()
      } else {
        setWidgetError(resolveSupportError(res, 'Failed to send message'))
      }
    } catch (err) {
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

    try {
      setSending(true)
      const res = await createGuestTicket({
        contact: guestContact.trim(),
        content: guestMessage.trim(),
      })
      if (res.success && res.data) {
        const sessionKey = res.data.guest_session_key || ''
        setGuestSession(sessionKey)
        try {
          localStorage.setItem(GUEST_SESSION_KEY, sessionKey)
        } catch {}
        setGuestMessage('')
      } else {
        setWidgetError(
          resolveSupportError(res, 'Failed to create support request')
        )
      }
    } catch (err) {
      setWidgetError(
        resolveSupportError(err, 'Failed to create support request')
      )
    } finally {
      setSending(false)
    }
  }

  const handleGuestReply = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!guestReply.trim() || !guestSession) return

    setWidgetError(null)
    try {
      setSending(true)
      const res = await addGuestTicketMessage(guestSession, guestReply.trim())
      if (res.success) {
        setGuestReply('')
        void refetchGuestTicket()
      } else {
        setWidgetError(resolveSupportError(res, 'Failed to send reply'))
      }
    } catch (err) {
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
                        className={`max-w-[85%] rounded-xl px-3 py-2 text-xs shadow-xs ${
                          m.is_admin
                            ? 'bg-muted/80 mr-auto rounded-bl-xs border'
                            : 'bg-primary text-primary-foreground ml-auto rounded-br-xs'
                        }`}
                      >
                        <div className='mb-0.5 text-[10px] font-semibold opacity-75'>
                          {m.is_admin ? t('Support Agent') : t('You')}
                        </div>
                        <MessageContent content={m.content} isAdmin={m.is_admin} />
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
                            handleConnectHuman(guestTicketResp.data.ticket.id)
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
                  <Button
                    type='submit'
                    size='sm'
                    className='w-full'
                    disabled={sending}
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
                {activeLiveTicket ? (
                  <div className='space-y-2'>
                    <div className='text-muted-foreground border-b pb-2 text-[11px]'>
                      {t('Live Support')} · #{activeLiveTicket.id}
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
                              isAdmin={message.is_admin}
                            />
                          </div>
                        ))
                      )}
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
                            onClick={() => handleConnectHuman(activeLiveTicket.id)}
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

          {/* Footer Input Area */}
          {!auth.user && guestSession && guestTicketResp?.data ? (
            <CardFooter className='bg-card border-t p-3'>
              <form
                onSubmit={handleGuestReply}
                className='flex w-full items-center gap-2'
              >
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
                  disabled={sending || !guestReply.trim()}
                >
                  {sending ? (
                    <Loader2 className='h-4 w-4 animate-spin' />
                  ) : (
                    <Send className='h-4 w-4' />
                  )}
                </Button>
              </form>
            </CardFooter>
          ) : auth.user ? (
            <CardFooter className='bg-card border-t p-3'>
              <form
                onSubmit={handleSendQuickMessage}
                className='flex w-full items-center gap-2'
              >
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
                  disabled={sending || !quickMessage.trim()}
                >
                  {sending ? (
                    <Loader2 className='h-4 w-4 animate-spin' />
                  ) : (
                    <Send className='h-4 w-4' />
                  )}
                </Button>
              </form>
            </CardFooter>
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
