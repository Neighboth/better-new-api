import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { AdminTicketsPage } from '..'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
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
    })
  )
})
