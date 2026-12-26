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
    screen.getByRole('listbox').closest('[data-slot="select-content"]')
  ).toHaveClass('z-50')
  expect(
    within(screen.getByRole('region', { name: 'Clipping card' })).queryByRole(
      'listbox'
    )
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
})

test('a portaled option opens below the trigger instead of overlapping the selected item', async () => {
  render(
    <Select defaultValue='open'>
      <SelectTrigger aria-label='Status'>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value='open'>Open</SelectItem>
      </SelectContent>
    </Select>
  )

  const user = userEvent.setup()
  await user.click(screen.getByRole('combobox', { name: 'Status' }))
  await screen.findByRole('option', { name: 'Open' })
  const content = document.querySelector('[data-slot="select-content"]')
  expect(content).toHaveAttribute('data-align-trigger', 'false')
  expect(content).toHaveAttribute('data-side', 'bottom')
})

test('a portaled option does not activate the surrounding card click handler', async () => {
  const onCardClick = vi.fn()
  const onTriggerClick = vi.fn()
  render(
    <section onClick={onCardClick}>
      <Select
        defaultValue='open'
        items={[
          { value: 'open', label: 'Open' },
          { value: 'closed', label: 'Closed' },
        ]}
      >
        <SelectTrigger aria-label='Status' onClick={onTriggerClick}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='open'>Open</SelectItem>
          <SelectItem value='closed'>Closed</SelectItem>
        </SelectContent>
      </Select>
    </section>
  )

  const user = userEvent.setup()
  const trigger = screen.getByRole('combobox', { name: 'Status' })
  await user.click(trigger)
  expect(onTriggerClick).toHaveBeenCalled()
  await user.click(await screen.findByRole('option', { name: 'Closed' }))

  expect(trigger).toHaveTextContent('Closed')
  expect(onCardClick).not.toHaveBeenCalled()
})
