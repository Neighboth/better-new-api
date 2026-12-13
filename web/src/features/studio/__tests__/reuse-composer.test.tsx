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
import { mockMediaTracks } from '../components/__tests__/media-tracks'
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
    edit_mode: 'supported',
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

it('brings a video selected from history into view above the composer on short screens', async () => {
  const user = userEvent.setup()
  const restore = mockMediaTracks()
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }))
  try {
    renderStudio({
      id: 'saved-video',
      mode: 'video',
      prompt: 'portrait',
      status: 'ready',
      createdAt: 1,
      urls: ['/portrait.webm'],
      settings: { model: 'saved-model' },
    })
    const history = await screen.findByRole('button', {
      name: /Previous Generations/,
    })
    const canvas = history.closest<HTMLElement>('.overflow-y-auto')
    if (!canvas) throw new Error('Missing scrollable Studio canvas')
    canvas.scrollTop = 230
    await user.click(history)
    const dialog = await screen.findByRole('dialog', {
      name: 'Previous Generations',
    })
    expect(dialog.querySelector('video')).toHaveAttribute(
      'src',
      '/portrait.webm'
    )
    expect(dialog).toHaveClass('[@media(max-height:36rem)]:overflow-y-auto')
    await user.click(
      within(dialog).getByRole('button', { name: 'Show on Stage' })
    )
    await waitFor(() => expect(dialog).not.toBeInTheDocument())
    expect(canvas.scrollTop).toBe(0)
    expect(canvas.querySelector('video')).toHaveAttribute(
      'src',
      '/portrait.webm'
    )
    expect(canvas.querySelector('.studio-video-frame')).toHaveClass(
      'max-h-[min(364px,55dvh)]'
    )
    expect(canvas.querySelector('textarea')?.closest('.sticky')).toBeNull()
  } finally {
    restore()
    vi.unstubAllGlobals()
  }
})

it('recreation confirmation immediately submits the original inputs once without using the composer', async () => {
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
  await user.click(within(dialog).getByRole('button', { name: 'Recreate now' }))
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
          studio_replaces_item_id: saved.id,
        }),
      }),
      expect.anything()
    )
  )
  expect(post).toHaveBeenCalledOnce()
  expect(
    screen.getByPlaceholderText('What do you want to create?')
  ).toHaveValue('')
  cleanup()
  client.clear()
})

it('edit confirmation submits instructions and the original result without replacing the source card', async () => {
  const user = userEvent.setup()
  const saved: StudioItem = {
    id: 'edit-source',
    mode: 'video',
    prompt: 'original scene',
    status: 'ready',
    createdAt: 1,
    urls: ['/uploads/videos/42/result.mp4'],
    settings: {
      model: 'saved-model',
      duration: 5,
      ratio: '16:9',
      quality: 'high',
    },
  }
  const post = vi.spyOn(api, 'post').mockReturnValue(new Promise(() => {}))
  const client = renderStudio(saved)
  await user.click(
    await screen.findByRole('button', { name: /Previous Generations/ })
  )
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Editing instructions' }),
    'Turn the sky blue'
  )
  await user.click(screen.getByRole('button', { name: 'Start editing' }))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/pg/videos/generations',
      expect.objectContaining({
        model: 'saved-model',
        prompt: 'Turn the sky blue',
        image_url: saved.urls[0],
        metadata: expect.objectContaining({ operation: 'edit' }),
      }),
      expect.anything()
    )
  )
  const payload = post.mock.calls[0][1] as { metadata: Record<string, unknown> }
  expect(payload.metadata).not.toHaveProperty('studio_replaces_item_id')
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
      '/api/studio/references?model=first-model&mode=video',
      expect.any(FormData),
      expect.anything()
    )
  )
  expect(await screen.findByAltText('Start frame')).toHaveAttribute(
    'src',
    '/uploads/videos/42/studio-ref-frame.png'
  )
  const preview = screen.getByRole('button', { name: 'Preview: Start frame' })
  await user.click(preview)
  const modal = await screen.findByRole('dialog', {
    name: 'Preview: Start frame',
  })
  expect(within(modal).getByRole('img')).toHaveAttribute(
    'src',
    '/uploads/videos/42/studio-ref-frame.png'
  )
  await user.keyboard('{Escape}')
  await waitFor(() => expect(preview).toHaveFocus())
  expect(post).toHaveBeenCalledOnce()
  cleanup()
  client.clear()
})

it('opens saved media from history details without closing the parent dialog or re-submitting', async () => {
  const user = userEvent.setup()
  const client = renderStudio({
    id: 'saved',
    mode: 'video',
    createdAt: 1,
    prompt: 'fixture',
    settings: { model: 'saved-model' },
    urls: [],
    status: 'error',
    inputs: {
      prompt: 'fixture',
      settings: { model: 'saved-model' },
      details: {
        sourceMedia: { url: '/source.png', name: 'source', type: 'image' },
        startFrame: '/start.png',
        endFrame: '/end.png',
        referenceAudios: ['/track.wav'],
      },
    },
    details: {
      referenceImages: ['/one.png', '/two.png'],
      referenceVideos: ['/clip.mp4'],
    },
  })
  await user.click(
    await screen.findByRole('button', { name: /Previous Generations/ })
  )
  await user.click(await screen.findByRole('button', { name: 'Details' }))
  const details = await screen.findByRole('dialog', {
    name: 'Generation details',
  })
  for (const [label, url] of [
    ['Source media', '/source.png'],
    ['Start frame', '/start.png'],
    ['End frame', '/end.png'],
    ['Reference image 2', '/two.png'],
    ['Audio 1', '/track.wav'],
  ]) {
    const name = `Preview: ${label}`
    const trigger = within(details).getByRole('button', { name })
    trigger.focus()
    await user.keyboard('{Enter}')
    const modal = await screen.findByRole('dialog', { name })
    const close = within(modal).getByRole('button', { name: 'Close' })
    if (label === 'Audio 1') {
      const audio = within(modal).getByLabelText(label)
      expect(audio).toHaveAttribute('controls')
      expect(audio).toHaveAttribute('src', url)
      expect(audio).not.toHaveAttribute('autoplay')
      await user.click(close)
    } else {
      const image = within(modal).getByRole('img', { name: label })
      expect(image).toHaveAttribute('src', url)
      expect(image).toHaveClass('object-contain')
      await user.keyboard('{Escape}')
    }
    await waitFor(() => expect(trigger).toHaveFocus())
    expect(modal).not.toBeInTheDocument()
    expect(details).toBeVisible()
  }
  await user.click(within(details).getByRole('button', { name: 'Close' }))
  expect(details).not.toBeInTheDocument()
  cleanup()
  client.clear()
})
