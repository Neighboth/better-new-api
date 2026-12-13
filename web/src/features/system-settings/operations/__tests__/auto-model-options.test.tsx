import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { AutoModelSettingsSection } from '../auto-model-settings-section'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('offers site IDs with display names and excludes the auto router from its own rankings', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/option/auto_model_meta') {
      return {
        data: { success: true, data: { dimensions: ['smartest_first'] } },
      }
    }
    return {
      data: {
        success: true,
        data:
          config?.params?.scope === 'site'
            ? [{ id: 'site', display_name: 'Site Chat' }, { id: 'auto' }]
            : [],
      },
    }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={null}>
        <AutoModelSettingsSection
          defaultValues={{ enabled: true, routingModel: 'retired' }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  expect(screen.getByText('retired')).toBeVisible()
  for (const name of ['Routing model', 'Smartest to dumbest']) {
    await user.click(screen.getByRole('combobox', { name }))
    expect(
      await screen.findByRole('option', { name: 'Site Chat' })
    ).toBeVisible()
    expect(screen.queryByRole('option', { name: 'auto' })).toBeNull()
    await user.keyboard('{Escape}')
  }
  client.clear()
})
