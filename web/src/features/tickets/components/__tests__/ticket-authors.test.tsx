import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { getTicketDetail } from '../../api'
import type { TicketMessage } from '../../types'
import { TicketDetailView } from '../ticket-detail-view'

vi.mock('../../api', () => ({
  getTicketDetail: vi.fn(),
  setTicketPresence: vi.fn().mockResolvedValue({ success: true }),
}))

const messages: TicketMessage[] = [
  {
    id: 1,
    ticket_id: 27,
    user_id: 4,
    is_admin: false,
    user_name: 'Visitor',
    content: 'Question',
    created_at: 10,
  },
  {
    id: 2,
    ticket_id: 27,
    user_id: 8,
    is_admin: true,
    content: 'Human answer',
    created_at: 11,
  },
  {
    id: 3,
    ticket_id: 27,
    user_id: 0,
    is_admin: true,
    ai_model: 'assistant-named',
    ai_model_display_name: 'Helpful Assistant',
    content: 'Named model answer',
    created_at: 12,
  },
  {
    id: 4,
    ticket_id: 27,
    user_id: 0,
    is_admin: true,
    ai_model: 'assistant-unnamed',
    content: 'Unnamed model answer',
    created_at: 13,
  },
  {
    id: 5,
    ticket_id: 27,
    user_id: 0,
    is_admin: true,
    content: 'Historical answer',
    created_at: 14,
  },
]

beforeEach(() => {
  vi.stubGlobal(
    'WebSocket',
    class {
      close() {}
    }
  )
  vi.mocked(getTicketDetail).mockResolvedValue({
    success: true,
    data: {
      ticket: {
        id: 27,
        user_id: 4,
        title: 'Ticket authors',
        status: 'closed',
        category: 'technical',
        priority: 'normal',
        created_at: 10,
        updated_at: 14,
        last_reply_at: 14,
      },
      messages,
    },
  })
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

test('ticket authors have one name, no repeated role subtitle, and AI replies use a robot avatar', async () => {
  render(<TicketDetailView ticketId={27} onBack={vi.fn()} isAdminView />)

  expect(await screen.findByText('Named model answer')).toBeVisible()
  expect(screen.queryByText('Staff Member')).not.toBeInTheDocument()
  expect(screen.queryByText('Member')).not.toBeInTheDocument()
  expect(screen.getAllByText('Artificial intelligence')).toHaveLength(3)
  expect(
    screen.getAllByRole('img', { name: 'Artificial intelligence' })
  ).toHaveLength(3)
})

test('admin AI message headers show the model display name or original ID beside their timestamp', async () => {
  render(<TicketDetailView ticketId={27} onBack={vi.fn()} isAdminView />)

  const named = await screen.findByText('Helpful Assistant')
  expect(named).toHaveAttribute('title', 'assistant-named')
  expect(named.parentElement).toHaveTextContent(/1970-01-01/)
  expect(screen.getByText('assistant-unnamed')).toBeVisible()
  expect(screen.queryByText('assistant-named')).not.toBeInTheDocument()
})

test('user ticket history keeps model metadata out of its visible headers', async () => {
  render(<TicketDetailView ticketId={27} onBack={vi.fn()} />)

  expect(await screen.findByText('Named model answer')).toBeVisible()
  expect(screen.queryByText('Helpful Assistant')).not.toBeInTheDocument()
  expect(screen.queryByText('assistant-unnamed')).not.toBeInTheDocument()
})
