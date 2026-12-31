import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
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

it('video uploads consume weighted shared capacity and adding audio applies the conditional video cap', async () => {
  const errors = vi.spyOn(console, 'error')
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  client.setQueryData(['playground-runtime-config'], {
    ...EMPTY_PLAYGROUND_RUNTIME_CONFIG,
    video: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.video,
      enabled: true,
      models: [
        {
          model: 'reference-budget',
          reference_image: true,
          max_reference_images: 5,
          audio_reference: true,
          max_audio_references: 3,
          video_reference: true,
          max_video_references: 10,
          reference_video_weight: 3,
          max_total_references: 10,
          constraints: [{ min_audio_references: 1, max_video_references: 1 }],
        },
      ],
    },
    studio: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.studio,
      default_model: 'reference-budget',
      prompt_optimizer_model: 'optimizer',
    },
  })
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [], models: [], used_bytes: 0 } },
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const post = vi.spyOn(api, 'post').mockImplementation(async (_path, body) => {
    const file = (body as FormData).get('file') as File
    return {
      data: { success: true, data: { url: `/uploads/videos/42/${file.name}` } },
    }
  })
  render(
    <QueryClientProvider client={client}>
      <Studio />
    </QueryClientProvider>
  )
  const input = screen.getByLabelText('Add media file')
  fireEvent.change(input, {
    target: { files: [new File(['v'], 'source.mp4', { type: 'video/mp4' })] },
  })
  await screen.findByText('source.mp4')
  fireEvent.change(input, {
    target: {
      files: [
        new File(['v'], 'v1.mp4', { type: 'video/mp4' }),
        new File(['v'], 'v2.mp4', { type: 'video/mp4' }),
      ],
    },
  })
  await screen.findByRole('button', { name: 'Remove video reference 2' })
  fireEvent.change(input, {
    target: {
      files: [
        new File(['v'], 'v3.mp4', { type: 'video/mp4' }),
        new File(['v'], 'v4.mp4', { type: 'video/mp4' }),
      ],
    },
  })
  await screen.findByRole('button', { name: 'Remove video reference 3' })
  expect(
    screen.queryByRole('button', { name: 'Remove video reference 4' })
  ).not.toBeInTheDocument()
  expect(post).toHaveBeenCalledTimes(4)
  fireEvent.change(input, {
    target: { files: [new File(['a'], 'audio.wav', { type: 'audio/wav' })] },
  })
  await waitFor(() =>
    expect(
      screen.queryByRole('button', { name: 'Remove video reference 2' })
    ).not.toBeInTheDocument()
  )
  expect(
    screen.getByRole('button', { name: 'Remove video reference 1' })
  ).toBeInTheDocument()
  expect(errors.mock.calls.flat().join(' ')).not.toContain('same key')
})
