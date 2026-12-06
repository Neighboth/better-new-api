import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { createGuestTicket, createTicket } from '../api'

vi.mock('@/lib/api', () => ({ api: { post: vi.fn() } }))

afterEach(() => vi.resetAllMocks())

describe('support ticket captcha transport', () => {
  it('sends authenticated ticket challenge in headers, not the URL', async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { success: true } })

    await createTicket(
      {
        title: 'Help',
        category: 'technical',
        priority: 'normal',
        content: 'Need assistance',
      },
      { turnstile: 'one-time-token', captcha_provider: 'turnstile' }
    )

    expect(api.post).toHaveBeenCalledWith(
      '/api/ticket',
      expect.objectContaining({ title: 'Help' }),
      expect.objectContaining({
        headers: expect.objectContaining({
          'X-Captcha-Token': 'one-time-token',
          'X-Captcha-Provider': 'turnstile',
        }),
      })
    )
  })

  it('sends guest ticket challenge in headers, not query parameters', async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { success: true } })

    await createGuestTicket({
      contact: 'person@example.com',
      content: 'Need assistance',
      turnstile: 'one-time-token',
      captcha_provider: 'turnstile',
    })

    expect(api.post).toHaveBeenCalledWith(
      '/api/ticket/guest',
      { contact: 'person@example.com', content: 'Need assistance' },
      expect.objectContaining({
        headers: expect.objectContaining({
          'X-Captcha-Token': 'one-time-token',
          'X-Captcha-Provider': 'turnstile',
        }),
      })
    )
    expect(api.post).not.toHaveBeenCalledWith(
      expect.stringContaining('one-time-token'),
      expect.anything(),
      expect.anything()
    )
  })
})
