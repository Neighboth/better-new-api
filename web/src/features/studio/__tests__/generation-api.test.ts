import { AxiosError } from 'axios'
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
  it.each(['image', 'video'] as const)(
    'recovers %s by its exact item ID when the 202 response is lost without posting again',
    async (mode) => {
      const post = vi
        .spyOn(api, 'post')
        .mockRejectedValue(new AxiosError('Network Error', 'ERR_NETWORK'))
      const get = vi.spyOn(api, 'get').mockResolvedValue(
        history({
          ...pending,
          mode,
          status: mode === 'image' ? 'ready' : 'pending',
          urls: mode === 'image' ? ['https://cdn.example/result.png'] : [],
          taskId: mode === 'video' ? 'exact-task' : undefined,
        })
      )
      const payload = {
        model: 'model-a',
        prompt: 'sunset',
        metadata: { studio_async: true, studio_item_id: pending.id },
      }
      const result =
        mode === 'image'
          ? await generateImages(payload)
          : await generateVideo(payload)
      expect(result).toMatchObject(
        mode === 'image'
          ? { data: [{ url: 'https://cdn.example/result.png' }] }
          : { task_id: 'exact-task' }
      )
      expect(post).toHaveBeenCalledTimes(1)
      expect(get).toHaveBeenCalledWith(
        '/api/studio/items',
        expect.objectContaining({ params: { item_id: pending.id } })
      )
    }
  )

  it('does not turn an explicit validation rejection into recovery polling', async () => {
    const rejected = new AxiosError(
      'Request failed',
      'ERR_BAD_REQUEST',
      undefined,
      undefined,
      { status: 400 } as never
    )
    vi.spyOn(api, 'post').mockRejectedValue(rejected)
    const get = vi.spyOn(api, 'get')
    await expect(
      generateImages({
        model: 'model-a',
        prompt: 'sunset',
        metadata: { studio_async: true, studio_item_id: pending.id },
      })
    ).rejects.toBe(rejected)
    expect(get).not.toHaveBeenCalled()
  })

  it('recovers an ambiguous gateway failure for video with one submission rather than automatic retries', async () => {
    vi.useFakeTimers()
    const error = new AxiosError(
      'Bad Gateway',
      'ERR_BAD_RESPONSE',
      undefined,
      undefined,
      { status: 502 } as never
    )
    const post = vi.spyOn(api, 'post').mockRejectedValue(error)
    vi.spyOn(api, 'get').mockResolvedValue(
      history({ ...pending, mode: 'video', taskId: 'exact-task' })
    )
    const result = generateVideo({
      model: 'model-a',
      prompt: 'sunset',
      metadata: { studio_async: true, studio_item_id: pending.id },
    })
    const assertion = expect(result).resolves.toEqual({ task_id: 'exact-task' })
    await vi.runAllTimersAsync()
    await assertion
    expect(post).toHaveBeenCalledTimes(1)
  })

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
