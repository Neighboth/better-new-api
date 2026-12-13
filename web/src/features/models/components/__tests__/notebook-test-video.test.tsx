import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'

import { mockMediaTracks } from '@/features/studio/components/__tests__/media-tracks'
import { api } from '@/lib/api'

import { UnifiedDeploymentsPanel } from '../notebook-deployments-panel'

beforeEach(mockMediaTracks)
it('keeps a completed notebook video and the original URL accessible inline', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const deployments = {
    success: true,
    data: [
      {
        id: 5,
        name: 'clip',
        model_repo: 'demo/video',
        provider: 'modal',
        status: 'running',
        accelerator: 'CPU',
      },
    ],
  }
  client.setQueryData(['notebook-deployments', 'all'], deployments)
  client.setQueryData(['channels', 'groups'], { data: ['default'] })
  const url = '/output.webm'
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { job_id: 'result' } },
  })
  vi.spyOn(api, 'get').mockImplementation(async (path) => {
    if (path === '/api/deployments/notebooks/5/test/status/result') {
      return {
        data: {
          success: true,
          data: {
            status: 'completed',
            result: { type: 'video', media_url: url, latency_ms: 10 },
          },
        },
      }
    }
    return { data: deployments }
  })
  try {
    render(
      <QueryClientProvider client={client}>
        <UnifiedDeploymentsPanel
          enabledProviders={['modal']}
          createOpen={false}
          onCreateOpenChange={vi.fn()}
        />
      </QueryClientProvider>
    )
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    const dialog = await screen.findByRole('dialog')
    vi.useFakeTimers()
    await act(async () => {
      fireEvent.click(within(dialog).getByRole('button', { name: 'Test' }))
      await vi.advanceTimersByTimeAsync(1200)
    })
    expect(within(dialog).getByRole('link', { name: url })).toHaveAttribute(
      'href',
      url
    )
    expect(dialog).toHaveClass('overflow-y-auto')
    const video = dialog.querySelector('video')
    expect(video).toHaveAttribute('src', url)
    expect(video).toHaveAttribute('playsinline')
    expect(video).toHaveClass('object-contain')
    expect(dialog.querySelector('.studio-video-frame')).toHaveClass(
      'max-h-[min(18rem,45dvh)]'
    )
  } finally {
    vi.useRealTimers()
    vi.restoreAllMocks()
    client.clear()
  }
})
