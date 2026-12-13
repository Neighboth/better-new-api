import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { createOAuthFlow } from '@/features/auth/api'
import { OAUTH_BIND_CALLBACK_MESSAGE } from '@/features/auth/constants'
import {
  captureDiscordLink,
  forgetDiscordLink,
  pendingDiscordCode,
  resumeDiscordLink,
} from '@/features/auth/lib/discord-link'
import type { UserProfile } from '@/features/profile/types'
import { api } from '@/lib/api'
import { buildDiscordOAuthUrl } from '@/lib/oauth'

import { AccountBindingsTab } from '../account-bindings-tab'

const code = 'a'.repeat(43)
const profile: UserProfile = {
  id: 42,
  username: 'alice',
  display_name: 'Alice',
  role: 1,
  group: 'default',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  status: 1,
  aff_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  created_time: 1,
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  window.history.replaceState(null, '', '/')
  sessionStorage.clear()
  forgetDiscordLink()
})

function renderBindings(botEnabled = true, bound = false) {
  const client = new QueryClient()
  client.setQueryData(['status'], {
    discord_oauth: true,
    discord_client_id: '123',
    discord_link_enabled: botEnabled,
  })
  const onUpdate = vi.fn()
  const popup = {
    closed: false,
    sessionStorage,
    location: { replace: vi.fn() },
    close: vi.fn(),
    postMessage: vi.fn(),
  }
  vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window)
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { flow_token: 'session-state' } },
  })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: { action: 'bind' } } })
  render(
    <QueryClientProvider client={client}>
      <AccountBindingsTab
        profile={{ ...profile, discord_id: bound ? '8' : undefined }}
        onUpdate={onUpdate}
      />
    </QueryClientProvider>
  )
  return { onUpdate, popup, post, get }
}

test('Discord asks for the identify scope and a same-origin callback', () => {
  const url = new URL(buildDiscordOAuthUrl('123', 'session-state'))
  expect(url.searchParams.get('scope')).toBe('identify')
  expect(url.searchParams.get('redirect_uri')).toBe(
    `${location.origin}/oauth/discord`
  )
})

test('entering a link code requires confirmation and only a matching popup can complete it', async () => {
  const { onUpdate, popup, post, get } = renderBindings()
  const input = screen.getByLabelText('Discord link code')
  const submit = screen.getByRole('button', { name: 'Verify with Discord' })
  expect(submit).toBeDisabled()
  fireEvent.change(input, { target: { value: 'bad' } })
  expect(submit).toBeDisabled()
  fireEvent.change(input, { target: { value: code } })
  expect(post).not.toHaveBeenCalled()
  fireEvent.click(submit)
  await waitFor(() => expect(popup.location.replace).toHaveBeenCalledOnce())
  expect(post).toHaveBeenCalledWith(
    '/api/oauth/state',
    expect.objectContaining({
      provider: 'discord',
      intent: 'bind',
      discord_link_code: code,
    }),
    expect.anything()
  )
  expect(input).toHaveValue('')
  expect(popup.location.replace.mock.calls[0][0]).not.toContain(code)
  const data = {
    type: OAUTH_BIND_CALLBACK_MESSAGE,
    provider: 'discord',
    state: 'session-state',
    code: 'oauth-code',
  }
  fireEvent(
    window,
    new MessageEvent('message', {
      origin: location.origin,
      data,
      source: window,
    })
  )
  expect(get).not.toHaveBeenCalled()
  fireEvent(
    window,
    new MessageEvent('message', {
      origin: location.origin,
      data,
      source: popup as unknown as Window,
    })
  )
  await waitFor(() => expect(onUpdate).toHaveBeenCalledOnce())
  expect(get).toHaveBeenCalledWith(
    '/api/oauth/discord',
    expect.objectContaining({
      params: { state: 'session-state', code: 'oauth-code' },
    })
  )
})

test('a profile link pre-fills the code in memory, without submitting or exposing it in the login target', async () => {
  window.history.replaceState(null, '', `/profile#discord-link=${code}`)
  captureDiscordLink()
  expect(location.href).toBe(`${location.origin}/profile`)
  const { post } = renderBindings()
  expect(screen.getByLabelText('Discord link code')).toHaveValue(code)
  expect(post).not.toHaveBeenCalled()
  expect(JSON.stringify(sessionStorage)).not.toContain(code)
  expect(JSON.stringify(localStorage)).not.toContain(code)
})

test('a full-page OAuth login resumes at the profile without persisting or sending the link to the provider', async () => {
  window.history.replaceState(null, '', `/profile#discord-link=${code}`)
  captureDiscordLink()
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { flow_token: 'login-state' } },
  })
  const state = await createOAuthFlow('github', 'login')
  expect(post.mock.calls[0][1]).toMatchObject({
    intent: 'login',
    resume_discord_link: code,
  })
  expect(JSON.stringify(sessionStorage)).not.toContain(code)
  expect(state).toBe('login-state')
  forgetDiscordLink()
  expect(resumeDiscordLink('bad')).toBe(false)
  expect(pendingDiscordCode()).toBe('')
  const replacement = 'b'.repeat(43)
  expect(resumeDiscordLink(replacement)).toBe(true)
  expect(pendingDiscordCode()).toBe(replacement)
})

test('blocked popup leaves a valid code usable without spending it', () => {
  const { post } = renderBindings()
  vi.mocked(window.open).mockReturnValue(null)
  const input = screen.getByLabelText('Discord link code')
  fireEvent.change(input, { target: { value: code } })
  fireEvent.click(screen.getByRole('button', { name: 'Verify with Discord' }))
  expect(post).not.toHaveBeenCalled()
  expect(input).toHaveValue(code)
})

test('a disabled bot leaves ordinary Discord OAuth available without a code', async () => {
  const { post } = renderBindings(false)
  expect(screen.queryByLabelText('Discord link code')).toBeNull()
  fireEvent.click(
    screen.getByRole('button', { name: 'Connect your Discord account' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/oauth/state',
      expect.objectContaining({ provider: 'discord', intent: 'bind' }),
      expect.anything()
    )
  )
  expect(post.mock.calls[0][1]).not.toHaveProperty('discord_link_code')
})

test('an existing binding cannot be replaced with a bot code', () => {
  renderBindings(true, true)
  expect(screen.getByText('8')).toBeInTheDocument()
  expect(screen.queryByLabelText('Discord link code')).toBeNull()
})
