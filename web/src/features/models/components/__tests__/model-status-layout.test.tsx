import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { ModelMutateDrawer } from '../drawers/model-mutate-drawer'

vi.mock('@/lib/api', () => ({
  api: {
    get: vi.fn().mockResolvedValue({ data: { success: true, data: [] } }),
    post: vi.fn(),
    put: vi.fn(),
  },
}))
vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({ auth: { user: { role: 100 } } }),
}))

afterEach(cleanup)

test('the model pin switch uses the same row padding and section gap as adjacent status switches', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelMutateDrawer open onOpenChange={() => {}} />
    </QueryClientProvider>
  )
  const pin = await screen.findByRole('switch', { name: 'Pin in Model Square' })
  const pinRow = pin.closest('[data-slot="form-item"]')
  const enabledRow = screen
    .getByRole('switch', { name: 'Enabled' })
    .closest('[data-slot="form-item"]')
  const syncRow = screen
    .getByRole('switch', { name: 'Official Sync' })
    .closest('[data-slot="form-item"]')
  expect(pinRow).toHaveClass('py-3', 'border-y', 'min-h-16')
  expect(enabledRow).toHaveClass('py-3', 'border-y', 'min-h-16')
  expect(syncRow).toHaveClass('py-3', 'border-y', 'min-h-16')
  expect(pinRow?.parentElement).toBe(syncRow?.parentElement)
  expect(pinRow?.parentElement).toBe(enabledRow?.parentElement)
})
