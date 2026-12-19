import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { LiveSupportWidget } from '../live-support-widget'

const { I18nextProvider, initReactI18next } = await import('react-i18next')
const i18n = (await import('i18next')).default

await i18n.use(initReactI18next).init({ lng: 'en', resources: {} })

vi.mock('@/features/auth/hooks/use-captcha', () => ({
  useCaptcha: vi.fn(),
}))

vi.mock('@/components/turnstile', () => ({
  Turnstile: (props: { onVerify: (token: string) => void }) => (
    <button type='button' onClick={() => props.onVerify('verified-token')}>
      Verify challenge
    </button>
  ),
}))

vi.mock('@/stores/auth-store', () => ({ useAuthStore: vi.fn() }))

vi.mock('../../api', () => ({
  addGuestTicketMessage: vi.fn(),
  addTicketMessage: vi.fn(),
  connectHumanSupport: vi.fn(),
  connectHumanSupportGuest: vi.fn(),
  createGuestTicket: vi.fn(),
  createTicket: vi.fn(),
  downloadGuestTicketTranscript: vi.fn(),
  getGuestTicket: vi.fn(),
  getTicketConfig: vi.fn(),
  getTicketDetail: vi.fn(),
  getUserTickets: vi.fn(),
  setGuestTicketPresence: vi.fn(),
  setTicketPresence: vi.fn(),
  uploadGuestTicketMedia: vi.fn(),
  uploadTicketMedia: vi.fn(),
}))

const ticketAPI = await import('../../api')
const authStore = await import('@/stores/auth-store')
const captchaHook = await import('@/features/auth/hooks/use-captcha')
const nativeScrollTo = HTMLElement.prototype.scrollTo

const closedTicket = {
  id: 17,
  user_id: 3,
  title: 'Live Support',
  category: 'technical' as const,
  priority: 'normal' as const,
  status: 'closed' as const,
  last_reply_at: 10,
  created_at: 10,
  updated_at: 10,
  is_live_support: true,
  rating: 0,
}

async function renderWidget() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const view = render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <LiveSupportWidget />
      </I18nextProvider>
    </QueryClientProvider>
  )
  clients.push(client)
  return { ...view, client }
}

const clients: QueryClient[] = []

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(captchaHook.useCaptcha).mockReturnValue({
    captchaType: 'off',
    siteKey: '',
    isCaptchaEnabled: false,
    providers: [],
  })
  vi.mocked(authStore.useAuthStore).mockReturnValue({
    auth: { user: { id: 3 }, accessToken: '', session: null },
  } as never)
  vi.mocked(ticketAPI.getTicketConfig).mockResolvedValue({
    success: true,
    data: {
      enabled: true,
      live_support_enabled: true,
      notify_admin_on_new_ticket: false,
      notify_user_on_reply: false,
    },
  })
  vi.mocked(ticketAPI.getUserTickets).mockResolvedValue({
    success: true,
    data: { items: [closedTicket], total: 1 },
  })
  vi.mocked(ticketAPI.getTicketDetail).mockResolvedValue({
    success: true,
    data: { ticket: closedTicket, messages: [] },
  })
  vi.mocked(ticketAPI.setTicketPresence).mockResolvedValue({
    success: true,
    data: undefined,
  })
  vi.mocked(ticketAPI.setGuestTicketPresence).mockResolvedValue({
    success: true,
    data: undefined,
  })
})

afterEach(() => {
  clients.splice(0).forEach((client) => client.clear())
  vi.restoreAllMocks()
  vi.clearAllMocks()
  window.localStorage.clear()
  Object.defineProperty(HTMLElement.prototype, 'scrollTo', {
    configurable: true,
    value: nativeScrollTo,
  })
})

describe('LiveSupportWidget', () => {
  test('a closed live-support conversation no longer offers a rating', async () => {
    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    expect(
      await screen.findByText('This support ticket has been closed.')
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Start New Conversation' })
    ).toBeInTheDocument()
    expect(
      screen.queryByText('Rate your support experience (optional)')
    ).not.toBeInTheDocument()
  })

  test('the open widget exposes a labeled close button that collapses it', async () => {
    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    const closeButton = await screen.findByRole('button', { name: 'Close' })
    expect(closeButton).toHaveAttribute('title', 'Close')
    fireEvent.click(closeButton)

    expect(screen.getByRole('button', { name: 'Live Support' })).toBeVisible()
    expect(
      screen.queryByPlaceholderText('Type a message to support...')
    ).not.toBeInTheDocument()
  })

  test('the support panel fits the mobile viewport and keeps its close header above page banners', async () => {
    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    const panel = await screen.findByRole('region', { name: 'Live Support' })
    expect(panel).toHaveClass('max-h-[calc(100dvh-2rem)]', 'overflow-hidden')
    expect(panel.parentElement).toHaveClass('fixed', 'z-[65]')
    const close = screen.getByRole('button', { name: 'Close' })
    expect(close.closest('[data-slot="card-header"]')).toHaveClass('shrink-0')
  })

  test('a system join notice renders as a centered system line, not a user bubble', async () => {
    const activeTicket = { ...closedTicket, status: 'open' as const }
    vi.mocked(ticketAPI.getUserTickets).mockResolvedValue({
      success: true,
      data: { items: [activeTicket], total: 1 },
    })
    vi.mocked(ticketAPI.getTicketDetail).mockResolvedValue({
      success: true,
      data: {
        ticket: activeTicket,
        messages: [
          {
            id: 9,
            ticket_id: activeTicket.id,
            user_id: 0,
            is_admin: false,
            is_system: true,
            content:
              'You are now connected to human support. A support representative has joined the conversation.',
            created_at: 12,
          },
        ],
      },
    })

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    expect(
      await screen.findByText(
        'You are now connected to human support. A support representative has joined the conversation.'
      )
    ).toBeInTheDocument()
    expect(screen.queryByText('You')).not.toBeInTheDocument()
    expect(screen.queryByText('Support Agent')).not.toBeInTheDocument()
  })

  test('new support messages scroll the message list into view', async () => {
    const activeTicket = { ...closedTicket, status: 'open' as const }
    vi.mocked(ticketAPI.getUserTickets).mockResolvedValue({
      success: true,
      data: { items: [activeTicket], total: 1 },
    })
    vi.mocked(ticketAPI.getTicketDetail).mockResolvedValue({
      success: true,
      data: {
        ticket: activeTicket,
        messages: [
          {
            id: 4,
            ticket_id: activeTicket.id,
            user_id: 0,
            is_admin: true,
            content: 'Support agent reply',
            created_at: 11,
          },
        ],
      },
    })
    const scrollTo = vi.fn()
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', {
      configurable: true,
      value: scrollTo,
    })

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    const reply = await screen.findByText('Support agent reply')

    await waitFor(() => expect(scrollTo).toHaveBeenCalled())
    expect(scrollTo.mock.calls[0]).toEqual([{ top: 0, behavior: 'smooth' }])
    const scrollTarget = scrollTo.mock.contexts[0] as HTMLElement
    expect(scrollTarget.contains(reply)).toBe(true)
  })

  test('a guest without a session can start a conversation', async () => {
    vi.mocked(authStore.useAuthStore).mockReturnValue({
      auth: { user: null },
    } as never)

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    expect(
      await screen.findByRole('button', { name: 'Start Conversation' })
    ).toBeInTheDocument()
    expect(ticketAPI.getGuestTicket).not.toHaveBeenCalled()
  })

  test('a closed guest conversation offers a new chat without a rating or creation form', async () => {
    vi.mocked(authStore.useAuthStore).mockReturnValue({
      auth: { user: null },
    } as never)
    localStorage.setItem('guest_ticket_session', 'guest-session')
    vi.mocked(ticketAPI.getGuestTicket).mockResolvedValue({
      success: true,
      data: { ticket: closedTicket, messages: [] },
    })

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))

    expect(
      await screen.findByRole('button', { name: 'Start New Conversation' })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Start Conversation' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: '1 / 5' })
    ).not.toBeInTheDocument()
  })

  test('starting a new conversation dismisses the closed authenticated ticket', async () => {
    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'Start New Conversation' })
    )

    expect(
      await screen.findByPlaceholderText('Type a message to support...')
    ).toBeInTheDocument()
    expect(
      screen.queryByText('This support ticket has been closed.')
    ).not.toBeInTheDocument()
  })

  test('an authenticated first message shows CAPTCHA above the composer and requires verification', async () => {
    vi.mocked(captchaHook.useCaptcha).mockReturnValue({
      captchaType: 'turnstile',
      siteKey: 'test-site-key',
      isCaptchaEnabled: true,
      providers: [{ type: 'turnstile', siteKey: 'test-site-key' }],
    })

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    fireEvent.click(
      await screen.findByRole('button', { name: 'Start New Conversation' })
    )

    const verification = await screen.findByRole('group', {
      name: 'Human verification',
    })
    expect(verification).not.toHaveClass('border', 'rounded-lg', 'bg-muted/35')
    expect(
      screen.queryByText('Please complete the verification below to continue.')
    ).not.toBeInTheDocument()
    const input = await screen.findByPlaceholderText(
      'Type a message to support...'
    )
    expect(
      verification.compareDocumentPosition(input) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()

    fireEvent.change(input, { target: { value: 'Please help' } })
    const form = input.closest('form')
    expect(form).not.toBeNull()
    const submit = form?.querySelector('button[type="submit"]')
    expect(submit).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'Verify challenge' }))
    expect(submit).toBeEnabled()
  })

  test('a guest also sees the bare challenge without a verification panel or instruction', async () => {
    vi.mocked(authStore.useAuthStore).mockReturnValue({
      auth: { user: null },
    } as never)
    vi.mocked(captchaHook.useCaptcha).mockReturnValue({
      captchaType: 'turnstile',
      siteKey: 'test-site-key',
      isCaptchaEnabled: true,
      providers: [{ type: 'turnstile', siteKey: 'test-site-key' }],
    })
    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    const challenge = await screen.findByRole('button', {
      name: 'Verify challenge',
    })
    expect(challenge).toBeVisible()
    expect(
      screen.queryByText('Please complete the verification below to continue.')
    ).not.toBeInTheDocument()
    let ancestor = challenge.parentElement
    while (ancestor && ancestor.tagName !== 'FORM') {
      expect(ancestor).not.toHaveClass('border')
      ancestor = ancestor.parentElement
    }
  })

  test('a failed support reply displays an inline error and preserves the message without a toast', async () => {
    const activeTicket = { ...closedTicket, status: 'open' as const }
    vi.mocked(ticketAPI.getUserTickets).mockResolvedValue({
      success: true,
      data: { items: [activeTicket], total: 1 },
    })
    vi.mocked(ticketAPI.getTicketDetail).mockResolvedValue({
      success: true,
      data: { ticket: activeTicket, messages: [] },
    })
    vi.mocked(ticketAPI.addTicketMessage).mockRejectedValue(
      new Error('Support unavailable')
    )
    const errorToast = vi.spyOn(toast, 'error')

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    const input = await screen.findByPlaceholderText(
      'Type a message to support...'
    )
    fireEvent.change(input, { target: { value: 'Please help' } })
    const form = input.closest('form')
    expect(form).not.toBeNull()
    if (form) fireEvent.submit(form)

    expect(await screen.findByText('Support unavailable')).toBeInTheDocument()
    expect(input).toHaveValue('Please help')
    expect(errorToast).not.toHaveBeenCalled()
  })

  test('scrolling falls back to the message list when scrollTo is unavailable', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollTo', {
      configurable: true,
      value: undefined,
    })
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(480)
    const activeTicket = { ...closedTicket, status: 'open' as const }
    vi.mocked(ticketAPI.getUserTickets).mockResolvedValue({
      success: true,
      data: { items: [activeTicket], total: 1 },
    })
    vi.mocked(ticketAPI.getTicketDetail).mockResolvedValue({
      success: true,
      data: { ticket: activeTicket, messages: [] },
    })

    await renderWidget()
    fireEvent.click(await screen.findByRole('button', { name: 'Live Support' }))
    const messages = await screen.findByRole('log', {
      name: 'Support messages',
    })

    await waitFor(() => expect(messages.scrollTop).toBe(480))
  })
})
