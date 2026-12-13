import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { useModelAccess } from '../use-model-access'

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('checks the selected model on the server and pauses polling for the full cooldown', async () => {
  vi.useFakeTimers()
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          active: true,
          check_error: 'DISCORD_GATE_UNAVAILABLE',
          retry_after: 600,
        },
      },
    })
    .mockResolvedValue({
      data: {
        success: true,
        data: { active: true, discord_linked: true, in_server: true },
      },
    })
  const { result } = renderHook(() => useModelAccess('premium-video'))
  await act(async () => vi.advanceTimersByTimeAsync(599999))
  expect(get).toHaveBeenCalledWith(
    '/api/user/studio/discord-gate/status',
    expect.objectContaining({ params: { model: 'premium-video' } })
  )
  expect(get).toHaveBeenCalledTimes(1)
  await act(async () => vi.advanceTimersByTimeAsync(1))
  expect(get).toHaveBeenCalledTimes(2)
  expect(result.current.accessDialog).toBeNull()
})
