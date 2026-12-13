import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { findLatestVideoTask, generateVideo } from '../../api'

vi.mock('@/lib/api', () => ({ api: { post: vi.fn(), get: vi.fn() } }))

afterEach(() => vi.resetAllMocks())

describe('video submission', () => {
  it.each([429, 503])(
    'does not resubmit a limited or access-denied tool job (HTTP %s)',
    async (status) => {
      vi.useFakeTimers()
      try {
        const error = {
          isAxiosError: true,
          response: {
            status,
            headers: { 'retry-after': '600' },
            data: {
              error: {
                code:
                  status === 503
                    ? 'DISCORD_GATE_UNAVAILABLE'
                    : 'model_window_exceeded',
              },
            },
          },
        }
        vi.mocked(api.post).mockRejectedValue(error)
        const result = expect(
          generateVideo({ model: 'video-a', prompt: 'hello' })
        ).rejects.toBe(error)
        await vi.runAllTimersAsync()
        await result
        expect(api.post).toHaveBeenCalledTimes(1)
      } finally {
        vi.useRealTimers()
      }
    }
  )
  it('surfaces a validation failure returned with HTTP 200 instead of treating it as a missing task', async () => {
    vi.mocked(api.post).mockResolvedValue({
      data: { success: false, message: 'Unsupported quality' },
      headers: {},
    })
    await expect(
      generateVideo({ model: 'test', prompt: 'video', quality: '720p' })
    ).rejects.toThrow('Unsupported quality')
  })

  it('preserves the selected settings and uses the gateway task id from the header', async () => {
    vi.mocked(api.post).mockResolvedValue({
      data: { id: 'provider-id' },
      headers: { 'x-new-api-task-id': 'public-id' },
    })
    const payload = {
      model: 'seedance-2.0-fast',
      prompt: 'video',
      quality: '720p',
      ratio: '9:16',
      duration: 5,
    }
    const result = await generateVideo(payload)
    expect(result.task_id).toBe('public-id')
    expect(vi.mocked(api.post).mock.calls[0][1]).toEqual(payload)
  })
})

describe('Studio task recovery', () => {
  it('returns the public task saved for the exact Studio item', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          items: [
            { item_id: 'this-item', payload: { taskId: 'its-own-task' } },
          ],
        },
      },
    })
    await expect(
      findLatestVideoTask({ studioItemId: 'this-item' })
    ).resolves.toMatchObject({ task_id: 'its-own-task' })
    expect(api.get).toHaveBeenCalledWith(
      '/api/studio/items',
      expect.objectContaining({ params: { item_id: 'this-item' } })
    )
  })

  it('does not guess from unrelated tasks when its own submission has no ID yet', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          items: [
            { item_id: 'another-item', payload: { taskId: 'unrelated-task' } },
          ],
        },
      },
    })
    await expect(
      findLatestVideoTask({ studioItemId: 'this-item', model: 'same-model' })
    ).resolves.toBeNull()
    expect(api.get).toHaveBeenCalledTimes(1)
    expect(api.get).not.toHaveBeenCalledWith(
      '/api/task/self',
      expect.anything()
    )
  })
})
