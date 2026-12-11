import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../select'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test('a mobile select escapes a clipping card and restores focus after keyboard dismissal', async () => {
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
  render(
    <section aria-label='Clipping card' className='overflow-hidden'>
      <Select defaultValue='open' items={[{ value: 'open', label: 'Open' }]}>
        <SelectTrigger aria-label='Status'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='open'>Open</SelectItem>
        </SelectContent>
      </Select>
    </section>
  )
  const user = userEvent.setup()
  const trigger = screen.getByRole('combobox', { name: 'Status' })
  await user.click(trigger)
  expect(await screen.findByRole('option', { name: 'Open' })).toBeVisible()
  expect(
    within(screen.getByRole('region', { name: 'Clipping card' })).queryByRole(
      'listbox'
    )
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})
