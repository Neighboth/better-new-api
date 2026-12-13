import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { createUserMessage } from '../../../lib/message/message-utils'
import { PlaygroundChat } from '../playground-chat'

afterEach(cleanup)

it('moves the user bubble with the layout while keeping paragraphs and markdown left aligned', async () => {
  const messages = [createUserMessage('First paragraph\n\n- **Second line**')]
  const view = render(
    <PlaygroundChat messages={messages} messageLayoutMode='alternating' />
  )
  const paragraph = await screen.findByText('First paragraph')
  const emphasis = await screen.findByText('Second line')
  expect(emphasis.tagName).toBe('STRONG')
  expect(emphasis.closest('li')).toBeVisible()
  const bubbleLayout = paragraph.closest('.text-left')
  expect(bubbleLayout).toHaveClass('items-end')
  expect(emphasis.closest('.text-left')).toBe(bubbleLayout)
  expect(emphasis.closest('.text-right, .text-end')).toBeNull()

  view.rerender(<PlaygroundChat messages={messages} messageLayoutMode='left' />)
  expect(screen.getByText('First paragraph').closest('.text-left')).toHaveClass(
    'items-start'
  )
  expect(screen.getByText('Second line').closest('.text-left')).toHaveClass(
    'items-start'
  )
})
