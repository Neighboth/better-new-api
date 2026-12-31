import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { mockMediaTracks } from '@/features/studio/components/__tests__/media-tracks'
import { api } from '@/lib/api'

import { LogPayloadSection } from '../log-payload-section'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

function renderPayload() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <LogPayloadSection logId={42} requestId='req-42' enabled />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.mocked(api.get).mockReset()
  vi.stubGlobal(
    'URL',
    class extends URL {
      static createObjectURL = vi.fn(() => 'blob:retained-media')
      static revokeObjectURL = vi.fn()
    }
  )
  vi.stubGlobal('fetch', vi.fn())
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  return mockMediaTracks()
})
afterEach(() => vi.unstubAllGlobals())

describe('retained payload history and media', () => {
  test('loads completed task video larger than the inline attachment limit through the same private log', async () => {
    vi.mocked(api.get)
      .mockResolvedValueOnce({
        data: {
          success: true,
          data: {
            available: true,
            capture_version: 2,
            media: [
              {
                id: 'task-video',
                direction: 'response',
                kind: 'video',
                name: 'result.mp4',
                mime: 'video/mp4',
                status: 'retained',
              },
            ],
          },
        },
      })
      .mockResolvedValueOnce({
        data: new Blob([new Uint8Array(9 << 20)], { type: 'video/mp4' }),
      })
    const view = renderPayload()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Load media preview' })
    )
    expect(
      await screen.findByRole('link', { name: 'Download media' })
    ).toHaveAttribute('download', 'result.mp4')
    expect(view.container.querySelector('video')).toHaveAttribute(
      'src',
      'blob:retained-media'
    )
    expect(api.get).toHaveBeenCalledWith(
      '/api/log/42/payload/media/task-video',
      expect.objectContaining({ params: { request_id: 'req-42' } })
    )
    view.unmount()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:retained-media')
  })

  test('renders every supplied turn and discloses capture loss without calling complete retained content a preview', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          inline_allowed: false,
          capture_version: 2,
          messages: [
            { role: 'system', content: 'instruction' },
            ...Array.from({ length: 12 }, (_, i) => ({
              role: 'user',
              content: `retained-turn-${i}`,
            })),
          ],
          notices: ['request_size_limit', 'content_redacted'],
        },
      },
    })
    renderPayload()
    expect(await screen.findByText('retained-turn-5')).toBeVisible()
    expect(screen.getByText('retained-turn-11')).toBeVisible()
    expect(
      screen.getByText(
        'The request exceeded the capture limit. Some supplied content was not retained.'
      )
    ).toBeVisible()
    expect(
      screen.getByText(
        'Credentials or private gateway instructions were redacted.'
      )
    ).toBeVisible()
    expect(
      screen.queryByText(/Showing a structured preview/)
    ).not.toBeInTheDocument()
  })

  test.each([
    ['audio', 'audio/wav'],
    ['image', 'image/png'],
    ['video', 'video/mp4'],
  ])(
    'loads retained %s only through the authenticated endpoint and revokes its blob on close',
    async (kind, mime) => {
      vi.mocked(api.get).mockImplementation(async (url) => {
        if (String(url).includes('/media/')) {
          return { data: new Blob(['fixture'], { type: mime }) }
        }
        return {
          data: {
            success: true,
            data: {
              available: true,
              capture_version: 2,
              media: [
                {
                  id: 'asset-a',
                  direction: 'request',
                  kind,
                  name: `input.${kind}`,
                  mime,
                  size: 7,
                  status: 'retained',
                },
              ],
            },
          },
        }
      })
      const view = renderPayload()
      fireEvent.click(
        await screen.findByRole('button', { name: 'Load media preview' })
      )
      await waitFor(() =>
        expect(
          view.container.querySelector(kind === 'image' ? 'img' : kind)
        ).toHaveAttribute('src', 'blob:retained-media')
      )
      expect(api.get).toHaveBeenCalledWith(
        '/api/log/42/payload/media/asset-a',
        expect.objectContaining({
          responseType: 'blob',
          signal: expect.any(AbortSignal),
          disableDuplicate: true,
          params: { request_id: 'req-42' },
        })
      )
      expect(
        screen.getByRole('link', { name: 'Download media' })
      ).toHaveAttribute('download', `input.${kind}`)
      if (kind === 'video') {
        expect(screen.getAllByRole('button', { name: 'Play' })[0]).toBeVisible()
        expect(fetch).not.toHaveBeenCalled()
      }
      view.unmount()
      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:retained-media')
    }
  )

  test('shows a playback failure while preserving an authorized download', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (String(url).includes('/media/')) {
        return { data: new Blob(['fixture'], { type: 'audio/wav' }) }
      }
      return {
        data: {
          success: true,
          data: {
            available: true,
            capture_version: 2,
            media: [
              {
                id: 'asset-a',
                direction: 'request',
                kind: 'audio',
                name: 'input.wav',
                mime: 'audio/wav',
                status: 'retained',
              },
            ],
          },
        },
      }
    })
    const view = renderPayload()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Load media preview' })
    )
    await waitFor(() =>
      expect(view.container.querySelector('audio')).toHaveAttribute(
        'src',
        'blob:retained-media'
      )
    )
    const audio = view.container.querySelector('audio')
    expect(audio).not.toBeNull()
    if (!audio) throw new Error('audio element was not rendered')
    fireEvent.error(audio)
    expect(
      await screen.findByText(
        'Media preview could not be played. You can still download the retained file.'
      )
    ).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Download media' })
    ).toHaveAttribute('href', 'blob:retained-media')
  })

  test('provides retained files as downloads without embedding active documents', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (String(url).includes('/media/')) {
        return {
          data: new Blob(['%PDF-fixture'], { type: 'application/pdf' }),
        }
      }
      return {
        data: {
          success: true,
          data: {
            available: true,
            capture_version: 2,
            media: [
              {
                id: 'asset-a',
                direction: 'response',
                kind: 'file',
                name: 'result.pdf',
                mime: 'application/pdf',
                status: 'retained',
              },
            ],
          },
        },
      }
    })
    const view = renderPayload()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Load media preview' })
    )
    expect(
      await screen.findByRole('link', { name: 'Download media' })
    ).toHaveAttribute('download', 'result.pdf')
    expect(view.container.querySelector('iframe, object, embed')).toBeNull()
  })

  test('reports a denied media fetch without creating a public link or an object URL', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (String(url).includes('/media/')) throw new Error('denied')
      return {
        data: {
          success: true,
          data: {
            available: true,
            capture_version: 2,
            media: [
              {
                id: 'asset-a',
                direction: 'response',
                kind: 'image',
                name: 'result.png',
                mime: 'image/png',
                status: 'retained',
              },
            ],
          },
        },
      }
    })
    renderPayload()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Load media preview' })
    )
    expect(
      await screen.findByText('Media was not retained or has expired.')
    ).toBeVisible()
    expect(screen.queryByRole('link', { name: 'Download media' })).toBeNull()
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })

  test('aborts an in-flight media request on close and ignores a late response', async () => {
    let mediaSignal: AbortSignal | undefined
    let finish!: (value: { data: Blob }) => void
    vi.mocked(api.get).mockImplementation(async (url, config) => {
      if (String(url).includes('/media/')) {
        mediaSignal = config?.signal as AbortSignal
        return new Promise((resolve) => {
          finish = resolve
        })
      }
      return {
        data: {
          success: true,
          data: {
            available: true,
            capture_version: 2,
            media: [
              {
                id: 'asset-a',
                direction: 'response',
                kind: 'audio',
                name: 'output.wav',
                mime: 'audio/wav',
                size: 7,
                status: 'retained',
              },
            ],
          },
        },
      }
    })
    const view = renderPayload()
    fireEvent.click(
      await screen.findByRole('button', { name: 'Load media preview' })
    )
    await waitFor(() => expect(mediaSignal).toBeDefined())
    view.unmount()
    expect(mediaSignal?.aborted).toBe(true)
    await act(async () =>
      finish({ data: new Blob(['late'], { type: 'audio/wav' }) })
    )
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })

  test('never embeds unavailable or legacy remote URLs and explains missing historical capture', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          available: true,
          response: 'https://private.example/output.mp4?token=secret',
          media: [
            {
              id: 'asset-a',
              direction: 'response',
              kind: 'video',
              name: 'output.mp4',
              status: 'unavailable',
            },
          ],
        },
      },
    })
    const view = renderPayload()
    expect(
      await screen.findByText('Media was not retained or has expired.')
    ).toBeVisible()
    expect(
      screen.getByText(
        'Historical capture may be incomplete. Missing history or live media cannot be reconstructed.'
      )
    ).toBeVisible()
    expect(view.container.querySelector('video, audio, img')).toBeNull()
    expect(api.get).toHaveBeenCalledTimes(1)
  })
})
