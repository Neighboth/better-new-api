// @vitest-environment jsdom
import { readFileSync } from 'node:fs'

import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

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
  getCurrentVersion,
} from '../../lib/message/message-utils'
import type { ChatCompletionRequest, Message } from '../../types'
import { useChatHandler } from '../use-chat-handler'

const network = vi.hoisted(() => ({
  sources: [] as EventTarget[],
  requests: [] as ChatCompletionRequest[],
}))
vi.mock('sse.js', () => ({
  SSE: class extends EventTarget {
    constructor(_url: string, options: { payload: string }) {
      super()
      network.sources.push(this)
      network.requests.push(JSON.parse(options.payload))
    }
    stream() {}
    close() {}
  },
}))

beforeEach(() => {
  vi.useFakeTimers()
  network.sources.length = 0
  network.requests.length = 0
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
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
  vi.useRealTimers()
})

describe('streamed tool boundaries', () => {
  it.each([
    [400, 'sandbox_invalid_request', 'Invalid tool arguments', 2],
    [
      403,
      'sandbox_disabled',
      'Code execution is disabled by the administrator.',
      1,
    ],
    [
      413,
      'sandbox_workspace_full',
      'Sandbox storage is full. Free space or start a new chat.',
      1,
    ],
    [429, 'rate_limit', 'Too many requests, please try again later.', 1],
    [503, 'sandbox_busy', 'The sandbox is busy. Try again later.', 1],
    [
      503,
      'sandbox_workspace_unavailable',
      'The sandbox workspace is unavailable. Ask an administrator to check storage and permissions.',
      1,
    ],
    [
      503,
      'sandbox_unavailable',
      'OS isolation is required. Ask an administrator to check the sandbox worker.',
      1,
    ],
  ] as const)(
    'sends the declared execute_code payload and displays the HTTP %s reason',
    async (status, code, message, rounds) => {
      const expected = JSON.parse(
        readFileSync('../router/testdata/playground_execute.json', 'utf8')
      ) as { chat_uuid: string; language: string; code: string }
      const failure = Object.assign(
        new Error(`Request failed with status code ${status}`),
        {
          response: {
            status,
            headers: { 'retry-after': '600' },
            data: {
              success: false,
              message: 'untrusted detail',
              error: { code, message: 'untrusted detail' },
            },
          },
        }
      )
      vi.spyOn(api, 'post').mockRejectedValue(failure)
      let messages: Message[] = [
        createUserMessage('Calculate 6 * 7'),
        createLoadingAssistantMessage(),
      ]
      const { result } = renderHook(() =>
        useChatHandler({
          config: { ...DEFAULT_CONFIG, model: 'test-model', stream: true },
          chatUUID: expected.chat_uuid,
          parameterEnabled: DEFAULT_PARAMETER_ENABLED,
          toolsEnabled: { ...DEFAULT_TOOLS_ENABLED, execute_code: true },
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
      const tool = network.requests[0]?.tools?.find(
        (item) => item.function.name === 'execute_code'
      )
      expect(tool?.function.parameters).toMatchObject({
        required: ['language', 'code'],
        properties: {
          language: { enum: expect.arrayContaining([expected.language]) },
          code: { type: 'string' },
        },
      })
      const call = {
        index: 0,
        id: 'code-1',
        type: 'function',
        function: {
          name: 'execute_code',
          arguments: JSON.stringify({
            language: expected.language,
            code: expected.code,
          }),
        },
      }
      await act(async () => {
        const source = network.sources[0]
        source.dispatchEvent(
          new MessageEvent('message', {
            data: JSON.stringify({
              choices: [{ delta: { tool_calls: [call] } }],
            }),
          })
        )
        source.dispatchEvent(new MessageEvent('message', { data: '[DONE]' }))
      })
      expect(api.post).toHaveBeenCalledExactlyOnceWith(
        '/api/playground/execute',
        expected,
        expect.objectContaining({ skipErrorHandler: true })
      )
      expect(messages.at(-1)?.toolEvents?.[0]).toMatchObject({
        status: 'error',
        error: message,
      })
      expect(network.requests).toHaveLength(rounds)
      if (status === 400) {
        expect(network.requests[1]?.messages.at(-1)).toMatchObject({
          role: 'tool',
          content: JSON.stringify({ error: message }),
        })
      }
    }
  )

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
