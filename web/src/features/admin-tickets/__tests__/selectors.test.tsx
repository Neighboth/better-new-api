import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { AdminTicketsPage } from '..'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

test('closing a ticket from the mobile selector saves the row without opening its detail', async () => {
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
    matches: true,
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: () => false,
  }))
  const ticket = {
    id: 27,
    title: 'Payment',
    status: 'open',
    category: 'billing',
    priority: 'normal',
    last_reply_at: 100,
  }
  vi.mocked(api.get).mockResolvedValue({
    data: { success: true, data: { items: [ticket], total: 1 } },
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  render(<AdminTicketsPage />)
  const trigger = await screen.findByRole('combobox', { name: 'Status #27' })
  expect(trigger).toHaveTextContent('Open')
  const user = userEvent.setup()
  await user.pointer({ keys: '[TouchA]', target: trigger })
  const option = await screen.findByRole('option', { name: 'Closed' })
  expect(
    document.querySelector('[data-slot="select-content"]')
  ).toHaveAttribute('data-align-trigger', 'false')
  await user.pointer({ keys: '[TouchA]', target: option })
  await waitFor(() => expect(trigger).toHaveTextContent('Closed'))
  expect(api.put).toHaveBeenCalledExactlyOnceWith('/api/admin/ticket/27', {
    status: 'closed',
  })
  expect(screen.getByRole('combobox', { name: 'Status #27' })).toHaveAttribute(
    'aria-expanded',
    'false'
  )
  expect(screen.getByText('Payment')).toBeVisible()
})

test('ticket filters display translated labels before opening and submit the selected value', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: { success: true, data: { items: [], total: 0 } },
  })
  render(<AdminTicketsPage />)
  const status = screen.getByRole('combobox', { name: 'Status' })
  expect(status).toHaveTextContent('All Statuses')
  expect(screen.getByRole('combobox', { name: 'Category' })).toHaveTextContent(
    'All Categories'
  )
  expect(screen.getByRole('combobox', { name: 'Priority' })).toHaveTextContent(
    'All Priorities'
  )

  const user = userEvent.setup()
  await user.click(status)
  await user.click(await screen.findByRole('option', { name: 'Answered' }))
  expect(status).toHaveTextContent('Answered')
  await waitFor(() =>
    expect(api.get).toHaveBeenLastCalledWith('/api/admin/ticket', {
      params: expect.objectContaining({ status: 'answered' }),
      signal: expect.any(AbortSignal),
    })
  )
})
