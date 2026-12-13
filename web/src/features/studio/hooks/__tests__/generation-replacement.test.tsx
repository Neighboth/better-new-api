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

it.each(['ready', 'error'] as const)(
  'recreate completion %s replaces the original only when successful',
  async (status) => {
    const original: StudioItem = {
      id: 'old',
      mode: 'image',
      prompt: 'lake',
      createdAt: 1,
      status: 'ready',
      urls: ['/original.png'],
      settings: { model: 'image-model' },
    }
    localStorage.setItem(
      'better_studio_generations',
      JSON.stringify([original])
    )
    let complete: (value: unknown) => void = () => {}
    const post = vi.spyOn(api, 'post').mockImplementation(
      () =>
        new Promise((resolve) => {
          complete = resolve
        })
    )
    vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { items: [{ item_id: original.id, payload: original }] },
      },
    })
    const { result } = renderHook(() => useStudioGeneration())
    await waitFor(() => expect(result.current.items).toHaveLength(1))
    let generation: Promise<string | undefined> | undefined
    act(() => {
      generation = result.current.generateImage({
        prompt: 'lake',
        model: 'image-model',
        metadata: { studio_replaces_item_id: original.id },
      })
    })
    expect(
      result.current.items.find((item) => item.id === original.id)?.urls
    ).toEqual(original.urls)
    expect(post).toHaveBeenCalledOnce()
    await act(async () => {
      complete({
        data: { data: status === 'ready' ? [{ url: '/new.png' }] : [] },
      })
      await generation
    })
    expect(
      result.current.items.find((item) => item.id !== original.id)?.status
    ).toBe(status)
    expect(result.current.items.some((item) => item.id === original.id)).toBe(
      status === 'error'
    )
  }
)
