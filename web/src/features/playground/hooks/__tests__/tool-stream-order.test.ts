// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'

import {
  DEFAULT_CONFIG,
  DEFAULT_PARAMETER_ENABLED,
  DEFAULT_TOOLS_ENABLED,
} from '../../constants'
import {
  createLoadingAssistantMessage,
  createUserMessage,
  getCurrentVersion,
} from '../../lib/message/message-utils'
import type { Message } from '../../types'
import { useChatHandler } from '../use-chat-handler'

const network = vi.hoisted(() => ({ sources: [] as EventTarget[] }))
vi.mock('sse.js', () => ({
  SSE: class extends EventTarget {
    constructor() {
      super()
      network.sources.push(this)
    }
    stream() {}
    close() {}
  },
}))

beforeEach(() => {
  vi.useFakeTimers()
  network.sources.length = 0
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      accessToken: 'test-session',
      accessExpiresAt: Math.floor(Date.now() / 1000) + 3600,
    },
  }))
})

afterEach(() => {
  cleanup()
  useAuthStore.getState().auth.reset()
  vi.useRealTimers()
})

describe('streamed tool boundaries', () => {
  it('keeps buffered pre-tool text before the tool card, including a shared content/tool frame', async () => {
    let messages: Message[] = [
      createUserMessage('Search for this'),
      createLoadingAssistantMessage(),
    ]
    const { result } = renderHook(() =>
      useChatHandler({
        config: { ...DEFAULT_CONFIG, model: 'test-model', stream: true },
        parameterEnabled: DEFAULT_PARAMETER_ENABLED,
        toolsEnabled: { ...DEFAULT_TOOLS_ENABLED, web_search: true },
        models: [],
        thinkingEnabled: false,
        thinkingLevel: 'medium',
        onMessageUpdate: (update) => {
          messages = update(messages)
        },
      })
    )
    await act(async () => {
      result.current.sendChat(messages)
    })
    expect(network.sources).toHaveLength(1)
    const source = network.sources[0]
    act(() => {
      source.dispatchEvent(
        new MessageEvent('message', {
          data: JSON.stringify({
            choices: [{ delta: { content: 'I will search' } }],
          }),
        })
      )
      source.dispatchEvent(
        new MessageEvent('message', {
          data: JSON.stringify({
            choices: [
              {
                delta: {
                  content: ' now.',
                  tool_calls: [
                    {
                      index: 0,
                      id: 'search-1',
                      type: 'function',
                      function: {
                        name: 'web_search',
                        arguments: '{"query":"example"}',
                      },
                    },
                  ],
                },
              },
            ],
          }),
        })
      )
    })
    const assistant = messages.at(-1)
    expect(assistant).toBeDefined()
    if (!assistant) return
    expect(getCurrentVersion(assistant).content).toBe('I will search now.')
    expect(assistant.toolEvents?.[0]?.anchor).toBe('I will search now.'.length)
    expect(assistant.activeTool).toBe('web_search')
  })
})
