import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { EMPTY_PLAYGROUND_RUNTIME_CONFIG } from '@/features/playground/types'
import { api } from '@/lib/api'

import { Studio } from '..'

const clients: QueryClient[] = []
afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  localStorage.clear()
  sessionStorage.clear()
  vi.restoreAllMocks()
})

it('selecting an image ratio applies its Unicode prompt limit and submits and saves the selected ratio', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  client.setQueryData(['playground-runtime-config'], {
    ...EMPTY_PLAYGROUND_RUNTIME_CONFIG,
    image: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.image,
      enabled: true,
      models: [
        {
          model: 'image-rule',
          ratios: ['1:1', '9:16'],
          default_ratio: '1:1',
          max_prompt_length: 6,
          qualities: ['standard'],
          default_quality: 'standard',
          constraints: [{ ratios: ['9:16'], max_prompt_length: 3 }],
        },
      ],
    },
    studio: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.studio,
      default_model: 'image-rule',
      prompt_optimizer_model: 'optimizer',
    },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [], models: [], used_bytes: 0 } },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const post = vi.spyOn(api, 'post').mockReturnValue(new Promise(() => {}))
  render(
    <QueryClientProvider client={client}>
      <Studio />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'image-rule' }))
  await user.click(screen.getByRole('combobox', { name: 'Aspect ratio' }))
  await user.click(await screen.findByRole('option', { name: '9:16' }))
  await user.keyboard('{Escape}')
  const prompt = screen.getByPlaceholderText('What do you want to create?')
  fireEvent.change(prompt, { target: { value: 'A😀B' } })
  expect(prompt).toHaveValue('A😀')
  await user.click(prompt)
  await user.keyboard('{Control>}{Enter}{/Control}')
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/pg/images/generations',
      expect.objectContaining({ prompt: 'A😀', aspect_ratio: '9:16' }),
      expect.anything()
    )
  )
  const saved = JSON.parse(
    localStorage.getItem('better_studio_generations') ?? '[]'
  ) as Array<{
    settings: { ratio?: string }
    inputs: { settings: { ratio?: string } }
  }>
  expect(saved[0].settings.ratio).toBe('9:16')
  expect(saved[0].inputs.settings.ratio).toBe('9:16')
})
