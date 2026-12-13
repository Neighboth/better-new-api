import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { UsersMutateDrawer } from '../users-mutate-drawer'
import { UsersProvider } from '../users-provider'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderUser(loadBlocklist = true) {
  const row = {
    id: 1,
    username: 'member',
    display_name: 'Member',
    role: 1,
    status: 1,
    quota: 1,
    used_quota: 0,
    request_count: 0,
    group: 'default',
  }
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/user/1') return { data: { success: true, data: row } }
    if (url === '/api/user/1/blocklist') {
      return {
        data: {
          success: loadBlocklist,
          data: { blocked_channels: [], blocked_models: ['retired'] },
        },
      }
    }
    return {
      data: {
        success: true,
        data:
          config?.params?.scope === 'site'
            ? [{ id: 'site', display_name: 'Site Chat' }]
            : [],
      },
    }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <UsersMutateDrawer currentRow={row} open onOpenChange={vi.fn()} />
      </UsersProvider>
    </QueryClientProvider>
  )
  return client
}

it('prevents replacing a blocklist with empty selections if the initial fetch failed', async () => {
  const client = renderUser(false)
  expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load')
  expect(
    screen.getByRole('combobox', { name: 'Blocked models' })
  ).toBeDisabled()
  expect(document.querySelector('button[form="user-form"]')).toBeDisabled()
  client.clear()
})

it('shows the site catalogue in the blocked models picker for a user', async () => {
  const client = renderUser()
  const user = userEvent.setup()
  expect(await screen.findByText('retired')).toBeVisible()
  await user.click(
    await screen.findByRole('combobox', { name: 'Blocked models' })
  )
  await user.click(await screen.findByRole('option', { name: 'Site Chat' }))
  await user.keyboard('{Escape}')
  expect(screen.getByText('Site Chat')).toBeVisible()
  client.clear()
})
