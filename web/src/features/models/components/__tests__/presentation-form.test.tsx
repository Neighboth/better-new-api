import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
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
  model_name: 'chat-a',
  status: 1,
  sync_official: 1,
  created_time: 1,
  updated_time: 1,
  name_rule: 0,
  artificial_analysis_disabled: true,
  input_modalities: ['text', 'image'],
  output_modalities: ['text'],
}

function setup() {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (String(url).includes('/api/models/7')) {
      return { data: { success: true, data: model } }
    }
    if (url === '/api/payments/models/7/settings') {
      return {
        data: { success: true, data: { enabled: false, providers: [] } },
      }
    }
    if (
      String(url).includes('/api/option') ||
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
  vi.mocked(api.post).mockResolvedValue({
    data: { success: true, data: { ...model, id: 8 } },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return (currentRow?: Model) => (
    <QueryClientProvider client={client}>
      <ModelMutateDrawer
        open
        currentRow={currentRow}
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('editing loads declared modalities and AA disabling, then submits cleared values', async () => {
  const tree = setup()
  render(tree(model))
  const disabled = await screen.findByRole('switch', {
    name: 'Disable Artificial Analysis',
  })
  await waitFor(() => expect(disabled).toBeChecked())
  const inputs = screen.getByRole('group', { name: 'Input modalities' })
  expect(within(inputs).getByRole('checkbox', { name: 'Image' })).toBeChecked()
  fireEvent.click(within(inputs).getByRole('checkbox', { name: 'Image' }))
  fireEvent.click(disabled)
  fireEvent.click(screen.getByRole('button', { name: 'Update Model' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        artificial_analysis_disabled: false,
        input_modalities: ['text'],
        output_modalities: ['text'],
      })
    )
  )
})

test('switching from edit to create clears presentation settings rather than leaking the previous model', async () => {
  const tree = setup()
  const view = render(tree(model))
  await waitFor(() =>
    expect(
      screen.getByRole('switch', { name: 'Disable Artificial Analysis' })
    ).toBeChecked()
  )
  view.rerender(tree())
  await waitFor(() =>
    expect(
      screen.getByRole('switch', { name: 'Disable Artificial Analysis' })
    ).not.toBeChecked()
  )
  expect(
    within(screen.getByRole('group', { name: 'Input modalities' })).getByRole(
      'checkbox',
      { name: 'Text' }
    )
  ).not.toBeChecked()
  fireEvent.change(screen.getByRole('textbox', { name: 'Model ID *' }), {
    target: { value: 'new-a' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        artificial_analysis_disabled: false,
        input_modalities: [],
        output_modalities: [],
      })
    )
  )
})
