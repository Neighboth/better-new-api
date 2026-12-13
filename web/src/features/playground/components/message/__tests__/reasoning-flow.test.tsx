import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { createLoadingAssistantMessage } from '../../../lib/message/message-utils'
import type { Message } from '../../../types'
import { PlaygroundMessageContent } from '../playground-message-content'

function reasoningMessage(status: 'running' | 'done'): Message {
  const message = createLoadingAssistantMessage(1)
  message.status = status === 'running' ? 'streaming' : 'complete'
  message.versions[0].content = '\n\n'
  message.thoughts = [
    { id: 'before', content: 'Before searching', anchor: 0, timelineOrder: 0 },
  ]
  if (status === 'done') {
    message.thoughts.push({
      id: 'after',
      content: 'After searching',
      anchor: 2,
      timelineOrder: 2,
    })
  }
  message.toolEvents = [
    { id: 'search', name: 'web_search', status, anchor: 0, timelineOrder: 1 },
  ]
  return message
}

function messageContent(message: Message) {
  return (
    <PlaygroundMessageContent
      actions={null}
      alignment='left'
      message={message}
      versionContent={message.versions[0].content}
    />
  )
}

describe('reasoning and tool timeline disclosure', () => {
  it('keeps the tool between both thoughts inside a single disclosure after reopening saved content', async () => {
    const message = reasoningMessage('done')
    render(messageContent(message))

    const trigger = screen.getByRole('button', { name: /^Thought for/ })
    expect(
      screen.getAllByRole('button', { name: /^Thought for/ })
    ).toHaveLength(1)
    const content = document.getElementById(
      trigger.getAttribute('aria-controls') ?? ''
    )
    if (!content) {
      throw new Error('The reasoning disclosure must own its content')
    }
    const timeline = within(content)
    const before = await timeline.findByText('Before searching')
    const tool = timeline.getByRole('button', { name: 'Used 1 tools' })
    const after = await timeline.findByText('After searching')
    expect(
      before.compareDocumentPosition(tool) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      tool.compareDocumentPosition(after) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()

    fireEvent.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(await screen.findByText('After searching')).toBeVisible()
  })

  it('preserves the same open disclosure as a running tool completes and another thought arrives', async () => {
    const view = render(messageContent(reasoningMessage('running')))
    const trigger = screen.getByRole('button', { name: 'Thinking...' })
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    view.rerender(messageContent(reasoningMessage('done')))

    expect(screen.getByRole('button', { name: /^Thought for/ })).toBe(trigger)
    expect(
      screen.getAllByRole('button', { name: /^Thought for/ })
    ).toHaveLength(1)
    expect(await screen.findByText('After searching')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Used 1 tools' })).toBeVisible()
  })
})
