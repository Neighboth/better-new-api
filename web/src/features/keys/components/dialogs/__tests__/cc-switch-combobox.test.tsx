import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { getUserModels } from '@/lib/api'

import { CCSwitchDialog } from '../cc-switch-dialog'

vi.mock('@/lib/api', () => ({ getUserModels: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test('CC Switch preserves a custom name and imports the keyboard-selected catalogue model', async () => {
  vi.mocked(getUserModels).mockResolvedValue({
    success: true,
    data: ['backend-fast', 'backend-stable'],
  })
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <CCSwitchDialog open onOpenChange={vi.fn()} tokenKey='fixture-key' />
    </QueryClientProvider>
  )
  const name = screen.getByPlaceholderText('My Claude')
  fireEvent.focus(name)
  expect(name).toHaveValue('My Claude')
  fireEvent.change(name, { target: { value: 'My 日本語 provider' } })
  const model = screen.getAllByPlaceholderText('Select or enter model name')[0]
  fireEvent.focus(model)
  fireEvent.change(model, { target: { value: 'stable' } })
  await waitFor(() =>
    expect(screen.getByRole('option', { name: 'backend-stable' })).toBeVisible()
  )
  fireEvent.keyDown(model, { key: 'ArrowDown' })
  fireEvent.keyDown(model, { key: 'Enter' })
  fireEvent.click(screen.getByRole('button', { name: 'Open CC Switch' }))
  expect(open).toHaveBeenCalledOnce()
  const url = new URL(String(open.mock.calls[0][0]))
  expect(url.searchParams.get('name')).toBe('My 日本語 provider')
  expect(url.searchParams.get('model')).toBe('backend-stable')
  expect(url.searchParams.get('apiKey')).toBe('sk-fixture-key')
})
