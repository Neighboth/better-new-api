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
  const open = vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window)
  const post = vi
    .spyOn(api, 'post')
    .mockImplementation(async (url: string) => {
      if (url === '/api/oauth/discord/bind-code') {
        return {
          data: { success: true, data: { discord_id: '8' } },
        }
      }
      return {
        data: { success: true, data: { flow_token: 'session-state' } },
      }
    })
  render(
    <QueryClientProvider client={client}>
      <AccountBindingsTab
        profile={{ ...profile, discord_id: bound ? '8' : undefined }}
        onUpdate={onUpdate}
      />
    </QueryClientProvider>
  )
  return { onUpdate, popup, post, open }
}

test('Discord asks for the identify scope and a same-origin callback', () => {
  const url = new URL(buildDiscordOAuthUrl('123', 'session-state'))
  expect(url.searchParams.get('scope')).toBe('identify')
  expect(url.searchParams.get('redirect_uri')).toBe(
    `${location.origin}/oauth/discord`
  )
})

test('entering a link code binds directly without opening OAuth', async () => {
  const { onUpdate, post, open } = renderBindings()
  const input = screen.getByLabelText('Discord link code')
  const submit = screen.getByRole('button', { name: 'Bind Discord' })
  expect(submit).toBeDisabled()
  fireEvent.change(input, { target: { value: 'bad' } })
  expect(submit).toBeDisabled()
  fireEvent.change(input, { target: { value: code } })
  expect(post).not.toHaveBeenCalled()
  fireEvent.click(submit)
  await waitFor(() => expect(onUpdate).toHaveBeenCalledOnce())
  expect(post).toHaveBeenCalledWith(
    '/api/oauth/discord/bind-code',
    { code },
    expect.anything()
  )
  expect(open).not.toHaveBeenCalled()
  expect(input).toHaveValue('')
})

test('a profile link auto-binds the code in memory without exposing it in storage', async () => {
  window.history.replaceState(null, '', `/profile#discord-link=${code}`)
  captureDiscordLink()
  expect(location.href).toBe(`${location.origin}/profile`)
  const { post, onUpdate, open } = renderBindings()
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/oauth/discord/bind-code',
      { code },
      expect.anything()
    )
  )
  await waitFor(() => expect(onUpdate).toHaveBeenCalled())
  expect(open).not.toHaveBeenCalled()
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

test('a failed bind keeps the code and shows the server message', async () => {
  const { post } = renderBindings()
  post.mockResolvedValueOnce({
    data: { success: false, message: 'This link code has expired' },
  })
  const input = screen.getByLabelText('Discord link code')
  fireEvent.change(input, { target: { value: code } })
  fireEvent.click(screen.getByRole('button', { name: 'Bind Discord' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'This link code has expired'
  )
  expect(input).toHaveValue(code)
})

test('a disabled bot leaves ordinary Discord OAuth available without a code', async () => {
  const { post, open } = renderBindings(false)
  expect(screen.queryByLabelText('Discord link code')).toBeNull()
  fireEvent.click(
    screen.getByRole('button', { name: 'Connect your Discord account' })
  )
  await waitFor(() => expect(open).toHaveBeenCalled())
  expect(post).toHaveBeenCalledWith(
    '/api/oauth/state',
    expect.objectContaining({ provider: 'discord', intent: 'bind' }),
    expect.anything()
  )
  expect(post.mock.calls[0][1]).not.toHaveProperty('discord_link_code')
})

test('an existing binding cannot be replaced with a bot code', () => {
  renderBindings(true, true)
  expect(screen.getByText('8')).toBeInTheDocument()
  expect(screen.queryByLabelText('Discord link code')).toBeNull()
})
