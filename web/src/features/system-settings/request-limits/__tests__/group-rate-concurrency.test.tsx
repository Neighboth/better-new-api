import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { RateLimitVisualEditor } from '../rate-limit-visual-editor'

afterEach(cleanup)

test('editing a concurrency-only group preserves inherited request rate limits', async () => {
  const onChange = vi.fn()
  const onConcurrencyChange = vi.fn()
  const user = userEvent.setup()
  render(
    <RateLimitVisualEditor
      value='{"default":[50,30]}'
      concurrencyValue='{"vip":3}'
      onChange={onChange}
      onConcurrencyChange={onConcurrencyChange}
    />
  )
  const row = screen.getByRole('row', { name: /vip/ })
  expect(within(row).getAllByText('Default')).toHaveLength(2)
  await user.click(within(row).getByRole('button', { name: 'Edit' }))
  const dialog = screen.getByRole('dialog')
  expect(
    within(dialog).getByRole('switch', { name: 'Inherit default rate limits' })
  ).toBeChecked()
  const concurrency = within(dialog).getByRole('spinbutton', {
    name: 'Concurrency',
  })
  await user.clear(concurrency)
  await user.type(concurrency, '5')
  await user.click(within(dialog).getByRole('button', { name: 'Update' }))
  expect(JSON.parse(onChange.mock.lastCall?.[0])).toEqual({ default: [50, 30] })
  expect(JSON.parse(onConcurrencyChange.mock.lastCall?.[0])).toEqual({ vip: 5 })
})

test('clearing concurrency keeps an explicit group request rate override', async () => {
  const onChange = vi.fn()
  const onConcurrencyChange = vi.fn()
  const user = userEvent.setup()
  render(
    <RateLimitVisualEditor
      value='{"vip":[20,10]}'
      concurrencyValue='{"vip":0}'
      onChange={onChange}
      onConcurrencyChange={onConcurrencyChange}
    />
  )
  const row = screen.getByRole('row', { name: /vip/ })
  expect(within(row).getByText('Unlimited')).toBeVisible()
  await user.click(within(row).getByRole('button', { name: 'Edit' }))
  const dialog = screen.getByRole('dialog')
  await user.clear(
    within(dialog).getByRole('spinbutton', { name: 'Concurrency' })
  )
  await user.click(within(dialog).getByRole('button', { name: 'Update' }))
  expect(JSON.parse(onChange.mock.lastCall?.[0])).toEqual({ vip: [20, 10] })
  expect(JSON.parse(onConcurrencyChange.mock.lastCall?.[0])).toEqual({})
})
