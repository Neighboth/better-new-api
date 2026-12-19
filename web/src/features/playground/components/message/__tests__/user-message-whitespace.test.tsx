import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import { createUserMessage } from '../../../lib/message/message-utils'
import { PlaygroundChat } from '../../chat/playground-chat'

afterEach(cleanup)

describe('Playground user message whitespace', () => {
  it('keeps indentation, tabs, repeated spaces and blank lines verbatim', async () => {
    const content =
      'line one\n    indented line\nline three\n  two  spaces\n\n\nafter blanks\n\ttabbed'
    render(
      <PlaygroundChat
        messages={[createUserMessage(content)]}
        messageLayoutMode='alternating'
      />
    )

    const text = await screen.findByText(/line one/)
    expect(text.textContent).toBe(content)
    expect(text).toHaveClass('whitespace-pre-wrap')
  })

  it('still renders markdown lists and emphasis when the user writes them', async () => {
    render(
      <PlaygroundChat
        messages={[createUserMessage('First paragraph\n\n- **Second line**')]}
        messageLayoutMode='left'
      />
    )

    const emphasis = await screen.findByText('Second line')
    expect(emphasis.tagName).toBe('STRONG')
    expect(emphasis.closest('li')).toBeVisible()
  })
})
