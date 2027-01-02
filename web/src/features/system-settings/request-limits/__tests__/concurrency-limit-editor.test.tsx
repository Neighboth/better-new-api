import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test } from 'vitest'

import { ConcurrencyLimitEditor } from '../concurrency-limit-editor'

afterEach(cleanup)

function Editor() {
  const [value, setValue] = useState('{}')
  return <ConcurrencyLimitEditor value={value} onChange={setValue} />
}

test('a group can explicitly override with unlimited then return to inheriting the default', async () => {
  const user = userEvent.setup()
  render(<Editor />)
  expect(
    screen.getByText('All groups inherit the default concurrency limit.')
  ).toBeVisible()
  expect(
    screen.queryByRole('textbox', { name: /json/i })
  ).not.toBeInTheDocument()
  await user.type(screen.getByRole('textbox', { name: 'Group Name' }), 'vip')
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  const row = screen.getByRole('row', { name: /vip/ })
  expect(within(row).getByRole('spinbutton')).toHaveValue(0)
  await user.click(within(row).getByRole('button', { name: 'Delete · vip' }))
  expect(
    screen.getByText('All groups inherit the default concurrency limit.')
  ).toBeVisible()
})

test('negative and fractional concurrency limits cannot be added', async () => {
  const user = userEvent.setup()
  render(<Editor />)
  await user.type(screen.getByRole('textbox', { name: 'Group Name' }), 'vip')
  const input = screen.getByRole('spinbutton', { name: 'Concurrent requests' })
  await user.clear(input)
  await user.type(input, '-1')
  expect(screen.getByRole('button', { name: 'Add group' })).toBeDisabled()
  await user.clear(input)
  await user.type(input, '1.5')
  expect(screen.getByRole('button', { name: 'Add group' })).toBeDisabled()
})

test('editing an existing override rejects invalid limits without removing its row', async () => {
  const user = userEvent.setup()
  render(<Editor />)
  await user.type(screen.getByRole('textbox', { name: 'Group Name' }), 'vip')
  await user.click(screen.getByRole('button', { name: 'Add group' }))
  const input = within(screen.getByRole('row', { name: /vip/ })).getByRole(
    'spinbutton'
  )
  for (const value of ['-1', '1.5', '100001']) {
    fireEvent.change(input, { target: { value } })
    expect(input).toHaveValue(0)
    expect(screen.getByRole('row', { name: /vip/ })).toBeVisible()
  }
  fireEvent.change(input, { target: { value: '4' } })
  expect(input).toHaveValue(4)
})
