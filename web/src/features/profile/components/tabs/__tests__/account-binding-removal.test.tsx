import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import type { UserProfile } from '@/features/profile/types'
import { api } from '@/lib/api'

import { AccountBindingsTab } from '../account-bindings-tab'

const profile: UserProfile = {
  id: 42,
  username: 'alice',
  display_name: 'Alice',
  role: 1,
  group: 'default',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  status: 1,
  aff_count: 0,
  aff_quota: 0,
  aff_history_quota: 0,
  created_time: 1,
  discord_id: 'discord-123',
}

afterEach(() => vi.restoreAllMocks())

test('a bound Discord account can be removed from profile and refreshes profile data', async () => {
  vi.spyOn(api, 'delete').mockResolvedValue({
    data: { success: true, message: 'success' },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  client.setQueryData(['status'], {
    discord_oauth: false,
    discord_client_id: 'client-id',
    discord_link_enabled: false,
  })
  const onUpdate = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <AccountBindingsTab profile={profile} onUpdate={onUpdate} />
    </QueryClientProvider>
  )

  fireEvent.click(await screen.findByRole('button', { name: 'Unbind Discord' }))
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Unbind' }))

  await waitFor(() =>
    expect(api.delete).toHaveBeenCalledWith('/api/user/bindings/discord')
  )
  expect(onUpdate).toHaveBeenCalledOnce()
})
