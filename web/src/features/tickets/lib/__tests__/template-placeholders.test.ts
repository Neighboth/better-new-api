import { describe, expect, it } from 'vitest'

import { renderTicketTemplate } from '../template-placeholders'

describe('ticket reply template placeholders', () => {
  it('fills the reader details of the ticket and leaves unknown placeholders intact', () => {
    const rendered = renderTicketTemplate(
      'Hello {username} (#{user_id}, {email}) about ticket #{ticket_id}, {unknown}',
      {
        username: 'ayse',
        userId: 42,
        email: 'ayse@example.test',
        ticketId: 9001,
      }
    )
    expect(rendered).toBe(
      'Hello ayse (#42, ayse@example.test) about ticket #9001, {unknown}'
    )
  })

  it('replaces placeholders with empty values when the reader has no username', () => {
    const rendered = renderTicketTemplate('Hi {username} ({user_id})', {
      userId: 7,
    })
    expect(rendered).toBe('Hi  (7)')
  })
})
