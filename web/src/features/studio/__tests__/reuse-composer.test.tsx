import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import {
  EMPTY_PLAYGROUND_RUNTIME_CONFIG,
  type MediaModelRuntime,
} from '@/features/playground/types'
import { api } from '@/lib/api'

import { Studio } from '..'
import type { StudioItem } from '../types'

afterEach(() => {
  cleanup()
  localStorage.clear()
  sessionStorage.clear()
  vi.restoreAllMocks()
})

function renderStudio(item?: StudioItem) {
  const model: MediaModelRuntime = {
    model: 'saved-model',
    display_name: 'Saved model',
    reference_image: true,
    audio_reference: true,
    video_reference: true,
    audio: true,
    durations: [5, 10],
    default_duration: 5,
    qualities: ['high'],
    default_quality: 'high',
    ratios: ['16:9'],
    default_ratio: '16:9',
  }
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  client.setQueryData(['playground-runtime-config'], {
    ...EMPTY_PLAYGROUND_RUNTIME_CONFIG,
    video: {
      ...EMPTY_PLAYGROUND_RUNTIME_CONFIG.video,
      enabled: true,
      models: [{ ...model, model: 'first-model' }, model],
    },
  })
  const rows = item ? [{ item_id: item.id, payload: item }] : []
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/studio/items') {
      return { data: { success: true, data: { items: rows } } }
    }
    return { data: { success: true, data: { models: [], used_bytes: 0 } } }
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  render(
    <QueryClientProvider client={client}>
      <Studio />
    </QueryClientProvider>
  )
  return client
}

it('recreation from account history restores all inputs and submits once only after Generate', async () => {
  const user = userEvent.setup()
  const details = {
    startFrame: '/start.png',
    endFrame: '/end.png',
    negativePrompt: 'no blur',
    referenceImages: ['/image.png'],
    referenceAudios: ['/audio.wav'],
    referenceVideos: ['/video.mp4'],
    audioEnabled: false,
    seed: 0,
  }
  const saved: StudioItem = {
    id: 'old-video',
    mode: 'video',
    prompt: 'original brief',
    status: 'error',
    error: 'previous error',
    createdAt: 1,
    urls: [],
    settings: {
      model: 'saved-model',
      duration: 10,
      ratio: '16:9',
      quality: 'high',
    },
    details,
  }
  const post = vi.spyOn(api, 'post').mockReturnValue(new Promise(() => {}))
  const client = renderStudio(saved)
  await user.click(
    await screen.findByRole('button', { name: /Previous Generations/ })
  )
  await user.click(await screen.findByRole('button', { name: 'Recreate' }))
  const dialog = screen.getByRole('dialog', { name: 'Recreate generation' })
  await user.click(
    within(dialog).getByRole('button', { name: 'Load into composer' })
  )
  await waitFor(() =>
    expect(
      screen.getByPlaceholderText('What do you want to create?')
    ).toHaveValue('original brief')
  )
  expect(screen.getByLabelText('Audio 1')).toHaveAttribute('src', '/audio.wav')
  expect(post).not.toHaveBeenCalled()
  await user.click(screen.getByTitle('Generate'))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/pg/videos/generations',
      expect.objectContaining({
        model: 'saved-model',
        prompt: 'original brief',
        duration: 10,
        start_frame: '/start.png',
        end_frame: '/end.png',
        negative_prompt: 'no blur',
        reference_images: ['/image.png', '/audio.wav', '/video.mp4'],
        metadata: expect.objectContaining({
          audio: false,
          seed: 0,
          reference_audio_count: 1,
          reference_video_count: 1,
        }),
      }),
      expect.anything()
    )
  )
  expect(post).toHaveBeenCalledOnce()
  cleanup()
  client.clear()
})

it('frame uploads use durable multipart URLs rather than data URI inputs', async () => {
  const user = userEvent.setup()
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { url: '/uploads/videos/42/studio-ref-frame.png' },
    },
  })
  const client = renderStudio()
  await user.click(await screen.findByRole('button', { name: 'Saved model' }))
  await user.click(
    screen.getByRole('button', { name: /Advanced Frame & Negative Options/ })
  )
  const upload = screen.getAllByLabelText('Upload Image')[0]
  await user.upload(
    upload,
    new File(['image'], 'frame.png', { type: 'image/png' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/studio/references',
      expect.any(FormData),
      expect.anything()
    )
  )
  expect(await screen.findByAltText('Start frame')).toHaveAttribute(
    'src',
    '/uploads/videos/42/studio-ref-frame.png'
  )
  cleanup()
  client.clear()
})
