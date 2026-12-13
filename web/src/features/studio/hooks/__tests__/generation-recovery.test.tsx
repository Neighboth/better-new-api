import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import type { StudioItem } from '../../types'
import { useStudioGeneration } from '../use-studio-generation'

afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it.each(['SUCCESS', 'FAILURE'])(
  'keeps only the committed server result when storage is full and the task reports %s',
  async (status) => {
    const url = '/uploads/videos/50/stored.mp4'
    const reason =
      'Video storage quota is full; free space in Storage before generating another video.'
    const task = {
      task_id: 'task_video',
      status,
      result_url: status === 'SUCCESS' ? url : 'https://media.example/expired',
      fail_reason: status === 'FAILURE' ? reason : '',
    }
    vi.spyOn(api, 'get').mockImplementation(async (path, config) => {
      if (path === '/api/media/storage') {
        return { data: { data: { limit_bytes: 100, used_bytes: 100 } } }
      }
      if (path === '/api/studio/items' && config?.params?.item_id) {
        const items = [
          { item_id: config.params.item_id, payload: { taskId: task.task_id } },
        ]
        return { data: { success: true, data: { items } } }
      }
      const items = path === '/api/task/self' ? [task] : []
      return { data: { success: true, data: { items } } }
    })
    vi.spyOn(api, 'post').mockResolvedValue({ data: { task_id: task.task_id } })
    vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
    const remove = vi.spyOn(api, 'delete').mockResolvedValue({ data: {} })
    const download = vi.fn().mockResolvedValue({ ok: false })
    vi.stubGlobal('fetch', download)
    const hook = renderHook(() => useStudioGeneration())
    await act(async () => {
      await hook.result.current.generateVideo({
        prompt: 'lake',
        model: 'video',
      })
    })
    const item = hook.result.current.items[0]
    if (status === 'SUCCESS') {
      expect(item).toMatchObject({ status: 'ready', urls: [url] })
    } else {
      expect(item).toMatchObject({ status: 'error', urls: [], error: reason })
    }
    expect(download).not.toHaveBeenCalled()
    expect(remove).not.toHaveBeenCalled()
  }
)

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

it('does not erase a completed new image when the older initial history request finally returns empty', async () => {
  let resolveHistory!: (value: unknown) => void
  vi.spyOn(api, 'get').mockReturnValue(
    new Promise((resolve) => {
      resolveHistory = resolve
    }) as ReturnType<typeof api.get>
  )
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { data: [{ url: 'https://cdn.example/result.png' }] },
  })
  const hook = renderHook(() => useStudioGeneration())
  await act(async () => {
    await hook.result.current.generateImage({
      model: 'model-a',
      prompt: 'sunset',
    })
  })
  expect(hook.result.current.items[0]?.status).toBe('ready')
  await act(async () => {
    resolveHistory({ data: { success: true, data: { items: [] } } })
  })
  expect(hook.result.current.items[0]?.urls).toEqual([
    'https://cdn.example/result.png',
  ])
})

it('does not replace a recovered result with a stale pending initial history snapshot', async () => {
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
  const ready = {
    ...pending,
    status: 'ready',
    urls: ['https://cdn.example/result.png'],
  }
  localStorage.setItem('better_studio_generations', JSON.stringify([pending]))
  let resolveHistory!: (value: unknown) => void
  const oldHistory = new Promise((resolve) => {
    resolveHistory = resolve
  })
  vi.spyOn(api, 'get').mockImplementation(
    (_path, config) =>
      (config?.params?.item_id
        ? Promise.resolve({ data: { data: { items: [{ payload: ready }] } } })
        : oldHistory) as ReturnType<typeof api.get>
  )
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const hook = renderHook(() => useStudioGeneration())
  await waitFor(() =>
    expect(hook.result.current.items[0]?.status).toBe('ready')
  )
  await act(async () => {
    resolveHistory({
      data: { data: { items: [{ item_id: pending.id, payload: pending }] } },
    })
  })
  expect(hook.result.current.items[0]?.status).toBe('ready')
  expect(hook.result.current.items[0]?.urls).toEqual(ready.urls)
})

it('navigation stops only browser polling and remount recovers the accepted result without resubmission', async () => {
  let submittedId = ''
  let pollSignal: AbortSignal | undefined
  let completed = false
  const post = vi
    .spyOn(api, 'post')
    .mockImplementation(async (_path, payload) => {
      submittedId = (payload as { metadata: { studio_item_id: string } })
        .metadata.studio_item_id
      return { data: { success: true, studio_item_id: submittedId } }
    })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  vi.spyOn(api, 'get').mockImplementation(async (_path, config) => {
    if (config?.params?.item_id) pollSignal = config.signal as AbortSignal
    const item: StudioItem = {
      id: submittedId,
      mode: 'image',
      prompt: 'sunset',
      createdAt: 1000,
      settings: { model: 'model-a' },
      status: completed ? 'ready' : 'pending',
      serverManaged: true,
      urls: completed ? ['https://cdn.example/result.png'] : [],
    }
    return {
      data: {
        success: true,
        data: {
          items: submittedId ? [{ item_id: submittedId, payload: item }] : [],
        },
      },
    }
  })
  const first = renderHook(() => useStudioGeneration())
  let generation!: Promise<string | undefined>
  act(() => {
    generation = first.result.current.generateImage({
      model: 'model-a',
      prompt: 'sunset',
    })
  })
  await waitFor(() => expect(pollSignal).toBeDefined())
  first.unmount()
  expect(pollSignal?.aborted).toBe(true)
  await generation
  expect(
    JSON.parse(localStorage.getItem('better_studio_generations') || '[]')[0]
      ?.status
  ).toBe('pending')
  completed = true
  const second = renderHook(() => useStudioGeneration())
  await waitFor(() =>
    expect(second.result.current.items[0]?.urls).toEqual([
      'https://cdn.example/result.png',
    ])
  )
  expect(post).toHaveBeenCalledTimes(1)
})
