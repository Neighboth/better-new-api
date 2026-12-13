import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import {
  DEFAULT_CONFIG,
  DEFAULT_PARAMETER_ENABLED,
  DEFAULT_TOOLS_ENABLED,
} from '../../constants'
import {
  createLoadingAssistantMessage,
  createUserMessage,
} from '../../lib/message/message-utils'
import { useChatHandler } from '../use-chat-handler'

const sources = vi.hoisted(() => [] as EventTarget[])
vi.mock('sse.js', () => ({
  SSE: class extends EventTarget {
    autoReconnect = true
    stream() {
      sources.push(this)
    }
    close() {
      this.autoReconnect = false
    }
  },
}))

function Chat(props: { stream: boolean }) {
  const chat = useChatHandler({
    config: { ...DEFAULT_CONFIG, model: 'premium-chat', stream: props.stream },
    parameterEnabled: DEFAULT_PARAMETER_ENABLED,
    toolsEnabled: DEFAULT_TOOLS_ENABLED,
    models: [],
    thinkingEnabled: false,
    thinkingLevel: 'medium',
    onMessageUpdate: () => undefined,
  })
  return (
    <>
      <button
        type='button'
        onClick={() =>
          chat.sendChat([
            createUserMessage('hi'),
            createLoadingAssistantMessage(),
          ])
        }
      >
        Send
      </button>
      {chat.accessDialog}
    </>
  )
}

afterEach(() => {
  cleanup()
  sources.length = 0
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

it.each([
  [true, 503],
  [false, 503],
  [true, 429],
  [false, 429],
] as const)('does not retry stream=%s HTTP %s', async (stream, status) => {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      accessToken: 'fixture',
      accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
    },
  }))
  const data = {
    error: {
      code: status === 503 ? 'DISCORD_GATE_UNAVAILABLE' : 'limited',
      message: 'unavailable',
    },
  }
  vi.spyOn(api, 'post').mockRejectedValue({ response: { status, data } })
  const user = userEvent.setup()
  render(<Chat stream={stream} />)
  await user.click(screen.getByRole('button', { name: 'Send' }))
  if (stream) {
    await waitFor(() => expect(sources).toHaveLength(1))
    await act(async () => {
      sources[0].dispatchEvent(
        Object.assign(
          new MessageEvent('error', { data: JSON.stringify(data) }),
          { responseCode: status }
        )
      )
    })
    expect(sources[0]).toMatchObject({ autoReconnect: false })
  }
  expect(sources.length + vi.mocked(api.post).mock.calls.length).toBe(1)
})

it.each([true, false])(
  'shows the Discord steps once and stops silent fallback with stream=%s',
  async (stream) => {
    useAuthStore.setState((state) => ({
      auth: {
        ...state.auth,
        accessToken: 'fixture',
        accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
      },
    }))
    const data = {
      error: {
        code: 'STUDIO_DISCORD_GATE_REQUIRED',
        message: 'Discord required',
      },
      discord_gate: { gated_models: ['premium-resolved'] },
    }
    vi.spyOn(api, 'post').mockRejectedValue({ response: { status: 403, data } })
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: {
          active: true,
          gated_models: ['premium-resolved'],
          discord_linked: true,
          in_server: false,
          invite_url: 'https://discord.gg/example',
        },
      },
    })
    const user = userEvent.setup()
    render(<Chat stream={stream} />)
    await user.click(screen.getByRole('button', { name: 'Send' }))
    if (stream) {
      await waitFor(() => expect(sources).toHaveLength(1))
      await act(async () => {
        sources[0].dispatchEvent(
          Object.assign(
            new MessageEvent('error', { data: JSON.stringify(data) }),
            { responseCode: 403 }
          )
        )
      })
    }
    expect(
      await screen.findByRole('dialog', { name: 'Discord Server Required' })
    ).toBeVisible()
    expect(api.get).toHaveBeenCalledWith(
      '/api/user/studio/discord-gate/status',
      expect.objectContaining({ params: { model: 'premium-resolved' } })
    )
    expect(screen.getByRole('button', { name: 'Join Server' })).toBeEnabled()
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(sources.length + vi.mocked(api.post).mock.calls.length).toBe(1)
  }
)
