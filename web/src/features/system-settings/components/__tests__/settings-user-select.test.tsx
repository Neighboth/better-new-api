import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsUserSelect } from '../settings-user-select'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test('selects a searched user by ID while preserving existing selections', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const keyword = new URL(url, 'http://localhost').searchParams.get('keyword')
    const items = keyword
      ? [{ id: 42, username: 'sample-user' }]
      : [{ id: 8, username: 'default-user' }]
    return { data: { success: true, data: { items } } }
  })
  function Selection() {
    const [selected, setSelected] = useState([7])
    return (
      <>
        <SettingsUserSelect
          id='users'
          selected={selected}
          onChange={setSelected}
        />
        <output aria-label='Selected user IDs'>
          {JSON.stringify(selected)}
        </output>
      </>
    )
  }
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <label htmlFor='users'>Exempt users</label>
      <Selection />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.type(
    screen.getByRole('combobox', { name: 'Search and select users...' }),
    'sample'
  )
  await user.click(
    await screen.findByRole('option', { name: 'sample-user (#42)' })
  )
  expect(screen.getByLabelText('Selected user IDs')).toHaveTextContent('[7,42]')
  await user.click(
    screen.getByRole('combobox', { name: 'Search and select users...' })
  )
  expect(
    await screen.findByRole('option', { name: 'default-user (#8)' })
  ).toBeVisible()
  client.clear()
})

test('uses the configured field label for the user selector', () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SettingsUserSelect
        aria-label='Ad-Free Users'
        selected={[]}
        onChange={() => undefined}
      />
    </QueryClientProvider>
  )

  expect(
    screen.getByRole('combobox', { name: 'Ad-Free Users' })
  ).toBeInTheDocument()
  client.clear()
})
