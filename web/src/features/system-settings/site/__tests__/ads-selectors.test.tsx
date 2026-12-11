import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { AdsSection } from '../ads-section'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

const clients: QueryClient[] = []
const actionContainers: HTMLDivElement[] = []

beforeEach(() => {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === '/api/group/') {
      return { data: { success: true, data: ['default', 'premium'] } }
    }
    if (url.startsWith('/api/user/search')) {
      return {
        data: {
          success: true,
          data: { items: [{ id: 7, username: 'reader' }] },
        },
      }
    }
    return { data: { success: true, data: { items: [], total: 0 } } }
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
})

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  for (const container of actionContainers.splice(0)) container.remove()
  vi.resetAllMocks()
})

function renderAds() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const actions = document.createElement('div')
  actionContainers.push(actions)
  document.body.append(actions)
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <AdsSection
          defaultValues={{
            AdsEnabled: true,
            AdsMode: 'custom',
            AdsSurfaces: 'blog,console,popup',
            AdsExemptGroups: '',
            AdsExemptUsers: '[]',
            CustomAds: '[]',
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
}

test('the ad source shows its translated label before the menu has been opened', () => {
  renderAds()
  expect(screen.getByRole('combobox', { name: 'Ad source' })).toHaveTextContent(
    'Custom image ads only'
  )
})

test('ad exemption selectors have field names and save group names and user IDs', async () => {
  renderAds()
  const user = userEvent.setup()
  const groups = screen.getByRole('combobox', { name: 'Ad-Free User Groups' })
  expect(groups).toHaveAccessibleDescription()
  await user.click(groups)
  await user.click(await screen.findByRole('option', { name: 'premium' }))
  await user.keyboard('{Escape}')

  const users = screen.getByRole('combobox', { name: 'Ad-Free Users' })
  expect(users).toHaveAccessibleDescription()
  await user.click(users)
  await user.click(await screen.findByRole('option', { name: 'reader (#7)' }))
  await user.keyboard('{Escape}')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))

  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith('/api/option/', {
      key: 'AdsExemptGroups',
      value: 'premium',
    })
  )
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith('/api/option/', {
      key: 'AdsExemptUsers',
      value: '[7]',
    })
  )
})
