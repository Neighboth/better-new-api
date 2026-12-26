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

it('offers site IDs with display names and keeps an unknown configured routing model visible', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url, config) => {
    if (url === '/api/option/auto_model_meta') {
      return {
        data: {
          success: true,
          data: { default_prompt: 'Return only one candidate ID.' },
        },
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
  const routingModel = screen.getByRole('combobox', { name: 'Routing model' })
  expect(routingModel).toHaveValue('retired')
  expect(
    screen.queryByRole('combobox', { name: 'Smartest to dumbest' })
  ).toBeNull()
  await user.click(routingModel)
  expect(await screen.findByRole('option', { name: 'Site Chat' })).toBeVisible()
  expect(screen.queryByRole('option', { name: 'auto' })).toBeNull()
  await user.type(routingModel, 'site')
  expect(screen.getByRole('option', { name: 'Site Chat' })).toBeVisible()
  expect(screen.queryByRole('option', { name: 'None' })).toBeNull()
  await user.keyboard('{Escape}')
  client.clear()
})
