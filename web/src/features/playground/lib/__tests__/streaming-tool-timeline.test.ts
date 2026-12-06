import { afterEach, describe, expect, it, vi } from 'vitest'

import { buildMessageRenderItems } from '../message/message-render-items'
import {
  applyStreamingChunk,
  completeAssistantMessage,
} from '../message/message-streaming-utils'
import {
  applyToolEventFinish,
  applyToolEventStart,
} from '../message/message-tool-utils'
import { createLoadingAssistantMessage } from '../message/message-utils'
import { messagesSchema } from '../storage/storage-schema'

afterEach(() => vi.restoreAllMocks())

describe('streaming tool timeline', () => {
  it('keeps multiple reasoning/tool rounds in arrival order even in the same millisecond', () => {
    vi.spyOn(Date, 'now').mockReturnValue(100)
    let message = applyStreamingChunk(
      createLoadingAssistantMessage(),
      'reasoning',
      'Before search'
    )
    message = applyToolEventStart(message, {
      id: 'search',
      name: 'web_search',
      status: 'running',
      startedAt: 100,
    })

    expect(buildMessageRenderItems(message).map((item) => item.kind)).toEqual([
      'thought',
      'tool-running',
    ])

    message = applyToolEventFinish(message, 'search', { status: 'done' })
    message = applyStreamingChunk(message, 'reasoning', 'Before fetch')
    message = applyToolEventStart(message, {
      id: 'fetch',
      name: 'fetch_webpage',
      status: 'running',
      startedAt: 100,
    })
    message = applyToolEventFinish(message, 'fetch', { status: 'done' })
    message = applyStreamingChunk(message, 'reasoning', 'After fetch')
    message = applyStreamingChunk(message, 'content', 'Answer')
    message = completeAssistantMessage(message)

    // The persisted chat must retain the exact same interleaving on refresh.
    const restored = messagesSchema.parse(structuredClone([message]))[0]
    const items = buildMessageRenderItems(restored)
    expect(items.map((item) => item.kind)).toEqual([
      'thought',
      'tool-group',
      'thought',
      'tool-group',
      'thought',
      'text',
    ])
    expect(
      items
        .filter((item) => item.kind === 'thought')
        .map((item) => item.thought.content)
    ).toEqual(['Before search', 'Before fetch', 'After fetch'])
  })

  it('appends cumulative post-tool reasoning without mutating an earlier message snapshot', () => {
    let message = applyToolEventStart(createLoadingAssistantMessage(), {
      id: 'search',
      name: 'web_search',
      status: 'running',
    })
    message = applyToolEventFinish(message, 'search', { status: 'done' })
    const previous = applyStreamingChunk(message, 'reasoning', 'Use')
    const next = applyStreamingChunk(previous, 'reasoning', 'Use results')

    expect(previous.thoughts?.[0].content).toBe('Use')
    expect(next.thoughts?.[0].content).toBe('Use results')
  })

  it('closes post-tool reasoning before text so later reasoning stays after that text', () => {
    let message = applyToolEventStart(createLoadingAssistantMessage(), {
      id: 'search',
      name: 'web_search',
      status: 'running',
    })
    message = applyToolEventFinish(message, 'search', { status: 'done' })
    message = applyStreamingChunk(message, 'reasoning', 'First pass')
    message = applyStreamingChunk(message, 'content', 'Interim answer')
    message = applyStreamingChunk(message, 'reasoning', 'Second pass')

    expect(buildMessageRenderItems(message).map((item) => item.kind)).toEqual([
      'tool-group',
      'thought',
      'text',
      'thought',
    ])
  })
})
