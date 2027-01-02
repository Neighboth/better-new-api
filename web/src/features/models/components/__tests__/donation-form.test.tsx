import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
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
  id: 87,
  model_name: 'public-chat',
  status: 1,
  sync_official: 1,
  created_time: 1,
  updated_time: 1,
  name_rule: 0,
}
const settings = '/api/payments/models/87/settings'

function setup(currentRow?: Model) {
  let failRead = true
  let failWrite = true
  const close = vi.fn()
  vi.mocked(api.get).mockImplementation(async (path) => {
    if (path === settings) {
      if (failRead) {
        failRead = false
        throw new Error('offline')
      }
      return {
        data: {
          success: true,
          data: { enabled: true, providers: ['epay:first'] },
        },
      }
    }
    if (path === '/api/payments/providers?purpose=model_donation') {
      return {
        data: {
          success: true,
          data: [
            { id: 'epay:first', name: 'First EPay', available: true },
            { id: 'direct:second', name: 'Second link', available: true },
          ],
        },
      }
    }
    if (path === '/api/models/87') {
      return { data: { success: true, data: model } }
    }
    if (path.startsWith('/api/option')) {
      return {
        data: {
          success: true,
          data: [{ key: 'ModelPrice', value: '{"public-chat":0.75}' }],
        },
      }
    }
    if (
      path === '/api/model/status/providers' ||
      path === '/api/channel/models'
    ) {
      return { data: { success: true, data: [] } }
    }
    return { data: { success: true, data: { items: [] } } }
  })
  vi.mocked(api.post).mockResolvedValue({
    data: { success: true, data: model },
  })
  vi.mocked(api.put).mockImplementation(async (path) => {
    if (path === settings && failWrite) {
      failWrite = false
      return { data: { success: false } }
    }
    return { data: { success: true } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelMutateDrawer open currentRow={currentRow} onOpenChange={close} />
    </QueryClientProvider>
  )
  return close
}

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('an unreadable donation setting blocks saving until retry loads the stored selection', async () => {
  setup(model)
  expect(
    await screen.findByText(
      'Donation settings could not be loaded',
      {},
      { timeout: 5000 }
    )
  ).toBeVisible()
  const update = screen.getByRole('button', { name: 'Update Model' })
  expect(update).toBeDisabled()
  expect(api.put).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('First EPay')).toBeVisible()
  expect(update).toBeEnabled()
}, 20000)

test('creating with donations validates providers and retries a failed save on the same numeric model', async () => {
  const close = setup()
  const user = userEvent.setup()
  fireEvent.change(screen.getByRole('textbox', { name: 'Model ID *' }), {
    target: { value: model.model_name },
  })
  fireEvent.click(screen.getByRole('switch', { name: 'Request donations' }))
  const save = screen.getByRole('button', { name: 'Save changes' })
  fireEvent.click(save)
  expect(
    await screen.findByText('Select at least one payment provider')
  ).toBeVisible()
  expect(api.post).not.toHaveBeenCalled()
  await user.click(
    await screen.findByRole('combobox', { name: 'Donation payment methods' })
  )
  await user.click(await screen.findByRole('option', { name: 'First EPay' }))
  await user.click(screen.getByRole('option', { name: 'Second link' }))
  await user.keyboard('{Escape}')
  expect(screen.getByRole('textbox', { name: 'Model ID *' })).toHaveValue(
    model.model_name
  )
  fireEvent.click(save)
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      settings,
      expect.objectContaining({ enabled: true }),
      expect.anything()
    )
  )
  expect(
    await screen.findByText(
      'The model was saved, but its donation settings were not. Try saving again.'
    )
  ).toBeVisible()
  expect(close).not.toHaveBeenCalled()
  expect(screen.getByText('First EPay')).toBeVisible()
  expect(screen.getByText('Second link')).toBeVisible()
  fireEvent.click(save)
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  expect(
    vi.mocked(api.post).mock.calls.filter(([url]) => url === '/api/models/')
  ).toHaveLength(1)
  const donations = vi
    .mocked(api.put)
    .mock.calls.filter(([url]) => url === settings)
  expect(donations).toHaveLength(2)
  expect(donations[1][1]).toEqual({
    enabled: true,
    providers: ['epay:first', 'direct:second'],
  })
  // A price configured independently before model creation was never loaded
  // into the blank form. Retrying the donation must not delete that price.
  expect(
    vi
      .mocked(api.put)
      .mock.calls.filter(([url]) => url.startsWith('/api/option'))
  ).toEqual([])
}, 20000)
