import { AxiosError, AxiosHeaders } from 'axios'
import { toast } from 'sonner'
import { describe, expect, test, vi } from 'vitest'

import { api } from '../http-client'

vi.mock('sonner', () => ({ toast: { error: vi.fn() } }))

describe('public authentication HTTP errors', () => {
  test('Redis-unavailable response shows translated recovery text to the caller', async () => {
    await expect(
      api.get('/api/verification', {
        disableDuplicate: true,
        adapter: async (config) => {
          throw new AxiosError(
            'Unavailable',
            'ERR_BAD_RESPONSE',
            config,
            null,
            {
              status: 503,
              statusText: 'Unavailable',
              config,
              headers: new AxiosHeaders(),
              data: {
                success: false,
                code: 'PUBLIC_AUTH_UNAVAILABLE',
                message: 'raw store error',
              },
            }
          )
        },
      })
    ).rejects.toBeInstanceOf(AxiosError)
    expect(toast.error).toHaveBeenCalledWith(
      'Service temporarily unavailable. Please try again later.'
    )
  })

  test('explicitly suppressed unavailable responses do not show a toast', async () => {
    await expect(
      api.get('/api/verification', {
        disableDuplicate: true,
        skipErrorHandler: true,
        adapter: async (config) => {
          throw new AxiosError(
            'Unavailable',
            'ERR_BAD_RESPONSE',
            config,
            null,
            {
              status: 503,
              statusText: 'Unavailable',
              config,
              headers: new AxiosHeaders(),
              data: { success: false, code: 'PUBLIC_AUTH_UNAVAILABLE' },
            }
          )
        },
      })
    ).rejects.toBeInstanceOf(AxiosError)
    expect(toast.error).not.toHaveBeenCalled()
  })
})
