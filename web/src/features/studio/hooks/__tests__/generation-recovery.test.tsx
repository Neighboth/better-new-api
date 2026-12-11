import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { StudioItem } from '../../types'
import { useStudioGeneration } from '../use-studio-generation'

afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
})

it('recovers an acknowledged image after remount without generating or billing again', async () => {
  const pending: StudioItem = {
    id: 'image-a',
    mode: 'image',
    prompt: 'sunset',
    createdAt: 1000,
    status: 'pending',
    urls: [],
    settings: { model: 'model-a' },
    serverManaged: true,
  }
  localStorage.setItem('better_studio_generations', JSON.stringify([pending]))
  const ready = {
    ...pending,
    status: 'ready',
    urls: ['https://cdn.example/image.png'],
  }
  vi.spyOn(api, 'get').mockImplementation(async (_path, config) => {
    const payload = config?.params?.item_id ? ready : pending
    return {
      data: {
        success: true,
        data: { items: [{ item_id: 'image-a', payload }] },
      },
    }
  })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const post = vi.spyOn(api, 'post')
  const hook = renderHook(() => useStudioGeneration())
  await waitFor(() =>
    expect(hook.result.current.items[0]?.status).toBe('ready')
  )
  expect(hook.result.current.items[0]?.urls).toEqual(ready.urls)
  expect(post).not.toHaveBeenCalled()
})

it('keeps a newly started image when a delayed initial history response is empty', async () => {
  let resolveHistory!: (value: unknown) => void
  const initialHistory = new Promise((resolve) => {
    resolveHistory = resolve
  })
  vi.spyOn(api, 'get').mockReturnValue(
    initialHistory as ReturnType<typeof api.get>
  )
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  vi.spyOn(api, 'post').mockReturnValue(new Promise(() => {}))
  const hook = renderHook(() => useStudioGeneration())
  act(() => {
    void hook.result.current.generateImage({
      model: 'model-a',
      prompt: 'sunset',
    })
  })
  expect(hook.result.current.items).toHaveLength(1)
  await act(async () => {
    resolveHistory({ data: { success: true, data: { items: [] } } })
  })
  expect(hook.result.current.items).toHaveLength(1)
  expect(hook.result.current.items[0].status).toBe('pending')
})
