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
*/
import { describe, expect, it } from 'vitest'

import type { Message, ThoughtBlock, ToolEvent } from '../../types'
import {
  buildMessageRenderItems,
  mergeAdjacentThoughts,
} from '../message/message-render-items'
import { createLoadingAssistantMessage } from '../message/message-utils'

function assistantMessage(content: string): Message {
  const message = createLoadingAssistantMessage(1)
  message.versions[0].content = content
  message.status = 'complete'
  return message
}

function thought(content: string, anchor: number): ThoughtBlock {
  return { id: `t-${anchor}-${content.length}`, content, anchor }
}

describe('mergeAdjacentThoughts', () => {
  it('merges thoughts separated only by whitespace (tool-only gap)', () => {
    const merged = mergeAdjacentThoughts('hello world', [
      thought('first pass', 5),
      thought('second pass', 5),
    ])

    expect(merged).toHaveLength(1)
    expect(merged[0].content).toBe('first pass\n\nsecond pass')
  })

  it('keeps thoughts apart when visible text sits between them', () => {
    const merged = mergeAdjacentThoughts('hello world', [
      thought('first pass', 0),
      thought('second pass', 8),
    ])

    expect(merged).toHaveLength(2)
  })

  it('keeps thoughts apart when a tool call sits between them', () => {
    const merged = mergeAdjacentThoughts(
      '',
      [
        { ...thought('first pass', 0), startedAt: 10, completedAt: 20 },
        { ...thought('second pass', 0), startedAt: 30, completedAt: 40 },
      ],
      [
        {
          id: 'call_1',
          name: 'web_search',
          status: 'done',
          anchor: 0,
          startedAt: 25,
          completedAt: 28,
        },
      ]
    )

    expect(merged).toHaveLength(2)
    expect(merged.map((block) => block.content)).toEqual([
      'first pass',
      'second pass',
    ])
  })
})

function itemShape(item: { kind: string; text?: string }) {
  return { kind: item.kind, text: item.text }
}

describe('buildMessageRenderItems', () => {
  it('does not split thought/tool/thought when streamed content contains only a newline gap', () => {
    const message = assistantMessage('\n\n')
    message.thoughts = [
      {
        id: 'before',
        content: 'Before searching',
        anchor: 0,
        timelineOrder: 0,
      },
      { id: 'after', content: 'After searching', anchor: 2, timelineOrder: 2 },
    ]
    message.toolEvents = [
      {
        id: 'search',
        name: 'web_search',
        status: 'done',
        anchor: 0,
        timelineOrder: 1,
      },
    ]
    expect(buildMessageRenderItems(message)).toMatchObject([
      {
        kind: 'reasoning-group',
        items: [
          { kind: 'thought', thought: { id: 'before' } },
          { kind: 'tool-group', events: [{ id: 'search' }] },
          { kind: 'thought', thought: { id: 'after' } },
        ],
      },
    ])
    expect(buildMessageRenderItems(message)).toHaveLength(1)
  })

  it('retains visible assistant prose as a real boundary between reasoning groups', () => {
    const message = assistantMessage('I found a result.')
    message.thoughts = [
      {
        id: 'before',
        content: 'Before searching',
        anchor: 0,
        timelineOrder: 0,
      },
      { id: 'after', content: 'Next step', anchor: 17, timelineOrder: 2 },
    ]
    message.toolEvents = [
      {
        id: 'search',
        name: 'web_search',
        status: 'done',
        anchor: 0,
        timelineOrder: 1,
      },
    ]
    expect(buildMessageRenderItems(message).map((item) => item.kind)).toEqual([
      'reasoning-group',
      'text',
      'thought',
    ])
  })
  it('interleaves thought blocks at their content position', () => {
    const message = assistantMessage('Let me check. Done!')
    message.thoughts = [thought('reasoning', 14)]

    const items = buildMessageRenderItems(message)

    expect(items.map(itemShape)).toEqual([
      { kind: 'text', text: 'Let me check. ' },
      { kind: 'thought', text: undefined },
      { kind: 'text', text: 'Done!' },
    ])
    expect(items[1]).toMatchObject({
      kind: 'thought',
      thought: { content: 'reasoning' },
    })
  })

  it('renders a running tool indicator at the call position', () => {
    const message = assistantMessage('searching now...')
    const event: ToolEvent = {
      id: 'call_1',
      name: 'web_search',
      status: 'running',
      anchor: 10,
    }
    message.toolEvents = [event]

    const items = buildMessageRenderItems(message)

    expect(items.map(itemShape)).toEqual([
      { kind: 'text', text: 'searching ' },
      { kind: 'tool-running', text: undefined },
      { kind: 'text', text: 'now...' },
    ])
    expect(items[1]).toMatchObject({
      kind: 'tool-running',
      event: { id: 'call_1' },
    })
  })

  it('renders finished tool events inline at their call position', () => {
    const message = assistantMessage('all done')
    message.toolEvents = [
      { id: 'call_1', name: 'web_search', status: 'done', anchor: 4 },
    ]

    const items = buildMessageRenderItems(message)

    expect(items.map(itemShape)).toEqual([
      { kind: 'text', text: 'all ' },
      { kind: 'tool-group', text: undefined },
      { kind: 'text', text: 'done' },
    ])
  })

  it('renders post-tool thinking after the tool call, not merged above it', () => {
    const message = assistantMessage('')
    message.toolEvents = [
      {
        id: 'call_1',
        name: 'web_search',
        status: 'done',
        anchor: 0,
        startedAt: 100,
        completedAt: 200,
      },
    ]
    message.thoughts = [
      {
        id: 't-before',
        content: 'before tool',
        anchor: 0,
        startedAt: 50,
        completedAt: 90,
      },
      {
        id: 't-after',
        content: 'after tool',
        anchor: 0,
        startedAt: 100,
        completedAt: 210,
      },
    ]

    const items = buildMessageRenderItems(message)

    expect(items.map((item) => item.kind)).toEqual(['reasoning-group'])
    expect(items[0]).toMatchObject({
      items: [
        { kind: 'thought', thought: { content: 'before tool' } },
        { kind: 'tool-group', events: [{ id: 'call_1' }] },
        { kind: 'thought', thought: { content: 'after tool' } },
      ],
    })
  })

  it('clamps anchors that exceed the content length', () => {
    const message = assistantMessage('short')
    message.thoughts = [thought('late thought', 999)]

    const items = buildMessageRenderItems(message)

    expect(items.map(itemShape)).toEqual([
      { kind: 'text', text: 'short' },
      { kind: 'thought', text: undefined },
    ])
  })

  it('keeps streamed reasoning after a tool below the tool row', () => {
    const message = assistantMessage('answer')
    message.toolEvents = [
      {
        id: 'call_1',
        name: 'web_search',
        status: 'done',
        anchor: 0,
        startedAt: 10,
        completedAt: 20,
      },
    ]
    message.thoughts = [
      {
        id: 'thought-after-tool',
        content: 'I used the result',
        anchor: 0,
        startedAt: 21,
        completedAt: 30,
      },
    ]

    const items = buildMessageRenderItems(message)

    expect(items.map((item) => item.kind)).toEqual(['reasoning-group', 'text'])
  })

  it('keeps active reasoning and tool cards in one ordered render flow', () => {
    const message = assistantMessage('answer')
    message.status = 'streaming'
    message.isReasoningStreaming = true
    message.reasoning = {
      content: 'checking the result',
      duration: 0,
      timelineOrder: 0,
    }
    message.toolEvents = [
      {
        id: 'call_1',
        name: 'web_search',
        status: 'done',
        anchor: 0,
        timelineOrder: 1,
      },
    ]

    const items = buildMessageRenderItems(message)

    expect(items.map((item) => item.kind)).toEqual(['reasoning-group', 'text'])
    expect(items[0]).toMatchObject({
      kind: 'reasoning-group',
      isStreaming: true,
      items: [
        { kind: 'thought', thought: { content: 'checking the result' } },
        { kind: 'tool-group', events: [{ id: 'call_1' }] },
      ],
    })
  })
})
