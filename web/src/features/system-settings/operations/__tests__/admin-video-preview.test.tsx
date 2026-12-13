import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'

import { mockMediaTracks } from '@/features/studio/components/__tests__/media-tracks'

import { AdminVideosTable } from '../admin-videos-table'

beforeEach(mockMediaTracks)
it('wraps a long model name and scrolls the details before collapsing the video controls', async () => {
  const user = userEvent.setup()
  const client = new QueryClient()
  const prompt = 'portrait '.repeat(80).trim()
  const model =
    'provider/very-long-video-generation-model-name-for-a-small-screen'
  client.setQueryData(['admin-generated-videos', 1, 10, ''], {
    items: [
      { key: 'a', username: 'viewer', model, video_url: '/clip.webm', prompt },
    ],
    total: 1,
  })
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }))
  try {
    render(
      <QueryClientProvider client={client}>
        <AdminVideosTable />
      </QueryClientProvider>
    )
    await user.click(screen.getByRole('button', { name: 'Watch' }))
    const dialog = await screen.findByRole('dialog', { name: /^viewer/ })
    expect(dialog).toHaveClass('flex-col', 'overflow-y-auto')
    expect(dialog).toHaveAccessibleDescription(prompt)
    expect(within(dialog).getByText(model)).toHaveClass(
      'max-w-full',
      'whitespace-normal'
    )
    expect(
      within(dialog).getByText(prompt).closest('[data-slot=dialog-header]')
    ).toHaveClass('overflow-y-auto')
    expect(dialog.querySelector('.studio-video-frame')).toHaveClass(
      'min-h-[var(--video-control-height)]'
    )
    const video = dialog.querySelector('video')
    expect(video).toHaveClass('object-contain')
    expect(video).toHaveAttribute('src', '/clip.webm')
    await user.keyboard('{Escape}')
    await waitFor(() => expect(video).not.toBeInTheDocument())
  } finally {
    vi.unstubAllGlobals()
    client.clear()
  }
})
