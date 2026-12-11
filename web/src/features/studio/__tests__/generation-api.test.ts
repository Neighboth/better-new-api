import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import {
  generateImages,
  generateVideo,
  pollStudioGeneration,
  uploadStudioReference,
} from '../api'
import type { StudioItem } from '../types'

afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

const pending: StudioItem = {
  id: 'item-a',
  mode: 'image',
  prompt: 'sunset',
  createdAt: 1000,
  status: 'pending',
  settings: { model: 'model-a' },
  urls: [],
  serverManaged: true,
}

function history(item: StudioItem) {
  return {
    data: {
      success: true,
      data: { items: [{ item_id: item.id, payload: item }] },
    },
  }
}

describe('asynchronous Studio generation', () => {
  it('polls the acknowledged image item until its durable URL is ready', async () => {
    vi.useFakeTimers()
    vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, studio_item_id: pending.id },
    })
    const get = vi
      .spyOn(api, 'get')
      .mockResolvedValueOnce(history(pending))
      .mockResolvedValueOnce(
        history({
          ...pending,
          status: 'ready',
          urls: ['/uploads/videos/42/image.png'],
        })
      )
    const result = generateImages({ model: 'model-a', prompt: 'sunset' })
    await vi.advanceTimersByTimeAsync(4000)
    await expect(result).resolves.toMatchObject({
      data: [{ url: '/uploads/videos/42/image.png' }],
    })
    expect(get).toHaveBeenCalledWith(
      '/api/studio/items',
      expect.objectContaining({ params: { item_id: 'item-a' } })
    )
  })

  it('returns the public video task ID only after server-side submission', async () => {
    vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, studio_item_id: pending.id },
    })
    vi.spyOn(api, 'get').mockResolvedValue(
      history({ ...pending, mode: 'video', taskId: 'public-task-1' })
    )
    await expect(
      generateVideo({ model: 'model-a', prompt: 'sunset' })
    ).resolves.toEqual({ task_id: 'public-task-1' })
  })

  it('recovers after a failed history request without resubmitting upstream', async () => {
    vi.useFakeTimers()
    vi.spyOn(api, 'get')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(
        history({
          ...pending,
          status: 'ready',
          urls: ['https://cdn.example/image.png'],
        })
      )
    const post = vi.spyOn(api, 'post')
    const result = pollStudioGeneration(pending.id)
    await vi.advanceTimersByTimeAsync(4000)
    await expect(result).resolves.toMatchObject({ status: 'ready' })
    expect(post).not.toHaveBeenCalled()
  })

  it('surfaces a persisted optimizer error rather than reporting a missing image', async () => {
    vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, studio_item_id: pending.id },
    })
    vi.spyOn(api, 'get').mockResolvedValue(
      history({
        ...pending,
        status: 'error',
        error: 'Prompt optimizer is not configured',
      })
    )
    await expect(
      generateImages({ model: 'model-a', prompt: 'sunset' })
    ).rejects.toThrow('Prompt optimizer is not configured')
  })

  it('stops polling on abort without submitting a replacement generation', async () => {
    vi.useFakeTimers()
    const controller = new AbortController()
    vi.spyOn(api, 'get').mockResolvedValue(history(pending))
    const post = vi.spyOn(api, 'post')
    const result = pollStudioGeneration(pending.id, controller.signal)
    const rejected = expect(result).rejects.toMatchObject({
      name: 'AbortError',
    })
    await vi.advanceTimersByTimeAsync(0)
    controller.abort()
    await rejected
    expect(post).not.toHaveBeenCalled()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('uploads the original file as multipart rather than embedding base64', async () => {
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: {
        success: true,
        data: {
          url: 'https://studio.example/uploads/videos/42/studio-ref-a.png',
        },
      },
    })
    const file = new File(['image bytes'], 'reference.png', {
      type: 'image/png',
    })
    await expect(uploadStudioReference(file)).resolves.toContain(
      '/studio-ref-a.png'
    )
    expect(post.mock.calls[0][0]).toBe('/api/studio/references')
    const form = post.mock.calls[0][1] as FormData
    expect(form.get('file')).toBe(file)
  })
})
