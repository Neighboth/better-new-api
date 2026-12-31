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

const current: Model = {
  id: 7,
  model_name: 'prompt-public',
  status: 1,
  sync_official: 1,
  created_time: 1,
  updated_time: 1,
  name_rule: 0,
  prompt_model_enabled: true,
  prompt_model_backend: 'backend-fast',
  prompt_model_system_prompt: 'Original prompt',
}

function setup(
  catalogueError = false,
  donationReady: Promise<void> = Promise.resolve()
): void {
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (String(url).includes('/api/models/7')) {
      return { data: { success: true, data: current } }
    }
    if (String(url).includes('/api/channel/models')) {
      return {
        data: {
          success: !catalogueError,
          data: [
            { id: 'prompt-public', display_name: 'This public model' },
            { id: 'backend-fast', display_name: 'Fast Assistant' },
            { id: 'backend-stable', display_name: 'Stable Assistant' },
          ],
        },
      }
    }
    if (url === '/api/payments/models/7/settings') {
      await donationReady
      return {
        data: { success: true, data: { enabled: false, providers: [] } },
      }
    }
    if (
      String(url).includes('/api/option') ||
      [
        '/api/payments/providers?purpose=model_donation',
        '/api/model/status/providers',
      ].includes(url)
    ) {
      return { data: { success: true, data: [] } }
    }
    return { data: { success: true, data: { items: [] } } }
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelMutateDrawer
        open
        currentRow={current}
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('background model searches display names and IDs, excludes itself and selects by keyboard', async () => {
  setup()
  const input = await screen.findByRole('combobox', {
    name: 'Background model',
  })
  await waitFor(() => expect(input).toHaveValue('Fast Assistant'))
  fireEvent.focus(input)
  expect(
    screen.queryByRole('option', { name: 'This public model' })
  ).not.toBeInTheDocument()
  fireEvent.change(input, { target: { value: 'Stable Assistant' } })
  expect(screen.getByRole('option', { name: 'Stable Assistant' })).toBeVisible()
  expect(
    screen.queryByRole('option', { name: 'Fast Assistant' })
  ).not.toBeInTheDocument()
  fireEvent.keyDown(input, { key: 'ArrowDown' })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(input).toHaveValue('Stable Assistant')
  expect(input).toHaveAttribute('aria-expanded', 'false')
  fireEvent.focus(input)
  fireEvent.change(input, { target: { value: 'backend-fast' } })
  expect(screen.getByRole('option', { name: 'Fast Assistant' })).toBeVisible()
  fireEvent.keyDown(input, { key: 'Escape' })
  expect(input).toHaveValue('Stable Assistant')
  fireEvent.click(screen.getByRole('button', { name: 'Update Model' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        prompt_model_backend: 'backend-stable',
      })
    )
  )
})

test('a search with no results keeps the saved backend and shows an empty state', async () => {
  setup()
  const input = await screen.findByRole('combobox', {
    name: 'Background model',
  })
  await waitFor(() => expect(input).toHaveValue('Fast Assistant'))
  fireEvent.focus(input)
  fireEvent.change(input, { target: { value: 'not-a-site-model' } })
  expect(screen.getByText('No matching items')).toBeVisible()
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(input).toHaveValue('Fast Assistant')
  fireEvent.click(screen.getByRole('button', { name: 'Update Model' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        prompt_model_backend: 'backend-fast',
      })
    )
  )
})

test('saving a long Unicode system prompt preserves leading and trailing whitespace', async () => {
  let resolveDonationSettings!: () => void
  const donationReady = new Promise<void>((resolve) => {
    resolveDonationSettings = resolve
  })
  setup(false, donationReady)
  const prompt = await screen.findByRole('textbox', { name: 'System prompt' })
  const text = `  \n${'Türkçe 日本語 🧭\t'.repeat(6000)}\n  `
  fireEvent.change(prompt, { target: { value: text } })
  const update = screen.getByRole('button', { name: 'Update Model' })
  expect(update).toBeDisabled()
  resolveDonationSettings()
  await waitFor(() => expect(update).toBeEnabled(), { timeout: 5000 })
  fireEvent.click(update)
  await waitFor(
    () =>
      expect(api.put).toHaveBeenCalledWith(
        expect.any(String),
        expect.objectContaining({
          prompt_model_system_prompt: text,
        })
      ),
    { timeout: 5000 }
  )
})

test('a failed site catalogue displays an error without erasing the saved backend', async () => {
  setup(true)
  const input = await screen.findByRole('combobox', {
    name: 'Background model',
  })
  await waitFor(() => expect(input).toHaveValue('backend-fast'))
  fireEvent.keyDown(input, { key: 'ArrowDown' })
  expect(await screen.findByText('Failed to load models')).toBeVisible()
  fireEvent.keyDown(input, { key: 'Escape' })
  expect(input).toHaveValue('backend-fast')
})
