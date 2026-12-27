import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { VideoJsPlayer } from '../video-js-player'
import { mockMediaTracks } from './media-tracks'

const writeText = vi.fn()

beforeEach(() => {
  mockMediaTracks()
  writeText.mockReset().mockResolvedValue(undefined)
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText },
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'clipboard')
})

function openContextMenu(container: HTMLElement) {
  fireEvent.contextMenu(
    container.querySelector('.studio-video-skin') ?? container
  )
}

it('copies the absolute media URL of a local video', async () => {
  const { container } = render(
    <VideoJsPlayer src='/uploads/videos/7/result.mp4' />
  )

  openContextMenu(container)
  fireEvent.click(screen.getByRole('button', { name: 'Copy video URL' }))

  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}/uploads/videos/7/result.mp4`
    )
  )
})

it('copies the media proxy URL instead of the raw upstream URL', async () => {
  const proxied = `/api/media/cache?url=${encodeURIComponent('https://cdn.example.com/video.mp4')}`
  const { container } = render(<VideoJsPlayer src={proxied} />)

  openContextMenu(container)
  fireEvent.click(screen.getByRole('button', { name: 'Copy video URL' }))

  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}${proxied}`
    )
  )
})

it('includes the selected quality parameter in the copied URL', async () => {
  const { container } = render(
    <VideoJsPlayer src='/uploads/videos/7/result.mp4' />
  )

  openContextMenu(container)
  fireEvent.click(screen.getByRole('button', { name: /Quality/ }))
  fireEvent.click(screen.getByRole('button', { name: '480p' }))

  openContextMenu(container)
  fireEvent.click(screen.getByRole('button', { name: 'Copy video URL' }))

  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}/api/media/cache?url=${encodeURIComponent('/uploads/videos/7/result.mp4')}&height=480`
    )
  )
})

it('copies a seekable URL at the current time without the live transcode parameters', async () => {
  const { container } = render(
    <VideoJsPlayer src='/uploads/videos/7/result.mp4' />
  )
  const video = container.querySelector('video')
  Object.defineProperty(video, 'currentTime', {
    configurable: true,
    value: 12.7,
  })

  openContextMenu(container)
  fireEvent.click(screen.getByRole('button', { name: /Quality/ }))
  fireEvent.click(screen.getByRole('button', { name: '480p' }))

  openContextMenu(container)
  fireEvent.click(
    screen.getByRole('button', { name: 'Copy video URL at current time' })
  )

  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}/api/media/cache?url=${encodeURIComponent('/uploads/videos/7/result.mp4')}#t=12`
    )
  )
})
