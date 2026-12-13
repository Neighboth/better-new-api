import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { mockMediaTracks } from '@/features/studio/components/__tests__/media-tracks'

import { SystemFilesSection } from '../system-files-section'

const file = 'portrait.webm'

function renderFiles() {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(
    ['admin-managed-files'],
    [{ id: 1, name: file, path: file, size: 500, is_dir: false }]
  )
  return render(
    <QueryClientProvider client={client}>
      <SystemFilesSection />
    </QueryClientProvider>
  )
}

beforeEach(mockMediaTracks)
beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }))
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('scrolls the editor footer instead of collapsing video controls on short screens', async () => {
  const user = userEvent.setup()
  renderFiles()
  await user.click(screen.getByRole('button', { name: file }))
  const dialog = await screen.findByRole('dialog')
  const video = dialog.querySelector('video')
  expect(video).toHaveAttribute('src', `/${file}`)
  expect(dialog).toHaveClass('overflow-y-auto')
  const frame = dialog.querySelector('.studio-video-frame')
  expect(frame?.closest('.overflow-y-auto')).toBe(dialog)
  expect(frame).toHaveClass(
    'min-h-[var(--video-control-height)]',
    'max-h-[60dvh]'
  )
  expect(video).toHaveClass('object-contain')
  expect(fetch).not.toHaveBeenCalled()
  expect(
    within(dialog).getByRole('button', { name: 'Preview in new tab' })
  ).toBeEnabled()
  await user.keyboard('{Escape}')
  await waitFor(() => expect(video).not.toBeInTheDocument())
})

it('bounds the upload preview and releases the local URL on cancellation', async () => {
  const user = userEvent.setup()
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:pending')
  const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
  const { container } = renderFiles()
  const input = container.querySelector<HTMLInputElement>('input[type=file]')
  if (!input) throw new Error('Missing upload input')
  await user.upload(input, new File(['sample'], file, { type: 'video/webm' }))
  const dialog = await screen.findByRole('dialog')
  const video = dialog.querySelector('video')
  expect(video).toHaveAttribute('src', 'blob:pending')
  expect(video).toHaveClass('object-contain')
  expect(dialog.querySelector('.studio-video-frame')).toHaveClass(
    'max-h-[min(14rem,50dvh)]',
    'shrink-0'
  )
  expect(fetch).not.toHaveBeenCalled()
  expect(dialog).toHaveClass('overflow-y-auto')
  await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  expect(revoke).toHaveBeenCalledWith('blob:pending')
})

it('keeps a direct video URL preview inline before download', async () => {
  const user = userEvent.setup()
  renderFiles()
  await user.click(screen.getByRole('button', { name: "URL'den İndir" }))
  const dialog = await screen.findByRole('dialog')
  await user.type(
    within(dialog).getByPlaceholderText('https://example.com/file.png'),
    'https://example.com/clip.mp4'
  )
  const video = dialog.querySelector('video')
  expect(video).toHaveAttribute('src', 'https://example.com/clip.mp4')
  expect(video).toHaveAttribute('playsinline')
  expect(video).toHaveClass('object-contain')
  expect(dialog.querySelector('.studio-video-frame')).toHaveClass(
    'max-h-[min(12rem,50dvh)]',
    'shrink-0'
  )
  expect(fetch).not.toHaveBeenCalled()
  expect(dialog).toHaveClass('overflow-y-auto')
})
