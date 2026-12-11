import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ensureDurableStudioMedia } from '../api'

afterEach(() => vi.restoreAllMocks())

it('leaves saved media URLs unchanged without downloading or uploading them', async () => {
  const fetchMedia = vi.spyOn(globalThis, 'fetch')
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValue(new Error('Unexpected upload'))

  await expect(
    ensureDurableStudioMedia('/uploads/videos/42/result.mp4', 'video')
  ).resolves.toBe('/uploads/videos/42/result.mp4')
  expect(fetchMedia).not.toHaveBeenCalled()
  expect(post).not.toHaveBeenCalled()
})

it.each([
  ['blob:local-image', 'image', 'image/png', 'png'],
  ['data:audio/wav;base64,UklGRg==', 'audio', 'audio/wav', 'wav'],
  ['blob:local-video', 'video', 'video/mp4', 'mp4'],
] as const)(
  'uploads %s with its correct media extension before reuse',
  async (url, kind, type, extension) => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      blob: async () => new Blob(['media'], { type }),
    } as Response)
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, data: { url: '/uploads/videos/42/saved' } },
    })

    await expect(ensureDurableStudioMedia(url, kind)).resolves.toBe(
      '/uploads/videos/42/saved'
    )
    const form = post.mock.calls[0][1] as FormData
    const file = form.get('file') as File
    expect(file.name).toBe(`studio-reuse.${extension}`)
    expect(file.type).toBe(type)
  }
)

it('rejects local media of the wrong modality before upload', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue({
    ok: true,
    blob: async () => new Blob(['audio'], { type: 'audio/wav' }),
  } as Response)
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValue(new Error('Unexpected upload'))

  await expect(
    ensureDurableStudioMedia('blob:wrong-image', 'image')
  ).rejects.toThrow('Local media type is not supported')
  expect(post).not.toHaveBeenCalled()
})

it('does not upload media when the original local URL is no longer available', async () => {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue({ ok: false } as Response)
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValue(new Error('Unexpected upload'))

  await expect(
    ensureDurableStudioMedia('blob:expired', 'video')
  ).rejects.toThrow('Local media is no longer available')
  expect(post).not.toHaveBeenCalled()
})
