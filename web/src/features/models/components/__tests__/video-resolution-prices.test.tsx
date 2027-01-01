import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import type { Model } from '../../types'
import { ModelMutateDrawer } from '../drawers/model-mutate-drawer'

vi.mock('@/lib/api', () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn() },
}))
vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({ auth: { user: { role: 100 } } }),
}))

const model: Model = {
  id: 7,
  model_name: 'video-model',
  status: 1,
  sync_official: 1,
  created_time: 1,
  updated_time: 1,
  name_rule: 0,
  video_second_prices: { '480p': 0.03, '1080p': 0.1 },
}

function setup(): void {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === '/api/models/7') {
      return { data: { success: true, data: model } }
    }
    if (url === '/api/payments/models/7/settings') {
      return {
        data: { success: true, data: { enabled: false, providers: [] } },
      }
    }
    if (url.startsWith('/api/option')) {
      return {
        data: {
          success: true,
          data: [
            {
              key: 'billing_setting.billing_mode',
              value: '{"video-model":"duration_second"}',
            },
          ],
        },
      }
    }
    if (
      [
        '/api/payments/providers?purpose=model_donation',
        '/api/model/status/providers',
        '/api/channel/models',
      ].includes(url)
    ) {
      return { data: { success: true, data: [] } }
    }
    return { data: { success: true, data: { items: [] } } }
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelMutateDrawer
        open
        currentRow={model}
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('adding and removing resolution rows saves the remaining prices and preserves a zero price', async () => {
  setup()
  expect(await screen.findByDisplayValue('480p')).toBeVisible()
  expect(screen.getByDisplayValue('1080p')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Add resolution price' }))

  const resolutions = screen.getAllByRole('textbox', { name: 'Resolution' })
  const prices = screen.getAllByRole('spinbutton', { name: 'Price (USD/s)' })
  expect(resolutions).toHaveLength(3)
  fireEvent.change(resolutions[2], { target: { value: ' 4k ' } })
  fireEvent.change(prices[2], { target: { value: '0' } })
  fireEvent.click(
    screen.getAllByRole('button', { name: 'Remove resolution price' })[0]
  )

  expect(screen.queryByDisplayValue('480p')).not.toBeInTheDocument()
  expect(screen.getAllByRole('textbox', { name: 'Resolution' })).toHaveLength(2)
  expect(screen.getByDisplayValue('1080p')).toBeVisible()
  const save = screen.getByRole('button', { name: 'Update Model' })
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)

  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      '/api/models/',
      expect.objectContaining({
        id: model.id,
        video_second_prices: { '1080p': 0.1, '4k': 0 },
      })
    )
  )
})

test('duplicate resolution names are rejected regardless of case or surrounding spaces', async () => {
  setup()
  await screen.findByDisplayValue('480p')
  fireEvent.click(screen.getByRole('button', { name: 'Add resolution price' }))
  fireEvent.change(screen.getAllByRole('textbox', { name: 'Resolution' })[2], {
    target: { value: ' 1080P ' },
  })
  const save = screen.getByRole('button', { name: 'Update Model' })
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)

  expect(
    await screen.findByText('Each resolution must be unique.')
  ).toBeVisible()
  expect(api.put).not.toHaveBeenCalled()
})
