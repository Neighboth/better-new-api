import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { StudioItemDetailsDialog } from '../studio-item-details-dialog'
import { VideoJsPlayer } from '../video-js-player'
import { mockMediaTracks } from './media-tracks'

const resizeCallbacks = new Map<Element, ResizeObserverCallback>()
beforeEach(mockMediaTracks)
beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false }))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      callback: ResizeObserverCallback
      constructor(callback: ResizeObserverCallback) {
        this.callback = callback
      }
      observe(target: Element) {
        resizeCallbacks.set(target, this.callback)
      }
      unobserve() {}
      disconnect() {}
    }
  )
})
afterEach(() => {
  resizeCallbacks.clear()
  vi.unstubAllGlobals()
})

it('opens a video reference in the shared player, and releases it on close', async () => {
  const user = userEvent.setup()
  render(
    <StudioItemDetailsDialog
      open
      onOpenChange={vi.fn()}
      item={{
        id: 'video',
        mode: 'video',
        status: 'ready',
        createdAt: 1,
        prompt: 'fixture',
        settings: {},
        urls: [],
        details: { referenceVideos: ['/clip.mp4'] },
      }}
    />
  )
  const name = 'Preview: Video 1'
  const trigger = screen.getByRole('button', { name })
  const thumbnail = trigger.querySelector('video')
  expect(thumbnail).toHaveClass('object-contain', 'max-h-[min(9rem,50dvh)]')
  expect(thumbnail).not.toHaveAttribute('controls')
  expect(thumbnail?.muted).toBe(true)
  expect(within(trigger).queryByRole('button')).toBeNull()
  expect(within(trigger).queryByRole('link')).toBeNull()
  expect(fetch).not.toHaveBeenCalled()
  trigger.focus()
  await user.keyboard('{Enter}')
  const modal = await screen.findByRole('dialog', { name })
  const video = modal.querySelector('.studio-video-skin video')
  expect(video).toHaveAttribute('src', '/clip.mp4')
  expect(video).toHaveClass('object-contain')
  expect(video).not.toHaveAttribute('autoplay')
  await user.click(within(modal).getByRole('button', { name: 'Close' }))
  await waitFor(() => expect(trigger).toHaveFocus())
  expect(video).not.toBeInTheDocument()
})

it('does not send browser-local video URLs to the media server', () => {
  const { container } = render(<VideoJsPlayer src='blob:local-video' />)
  expect(container.querySelector('video')).toHaveAttribute(
    'src',
    'blob:local-video'
  )
  expect(fetch).not.toHaveBeenCalled()
})

it.each([
  { width: 60, height: 960, player: { width: '128px', height: '90px' } },
  { width: 960, height: 60, player: { width: '128px', height: '72px' } },
])(
  'letterboxes $width × $height in a small card to keep playback controls usable',
  ({ width, height, player }) => {
    const { container } = render(<VideoJsPlayer src='/clip.webm' />)
    const video = container.querySelector('video')
    const frame = container.firstElementChild
    const resize = frame && resizeCallbacks.get(frame)
    if (!video || !frame || !resize) throw new Error('Missing player')
    Object.defineProperties(video, {
      videoWidth: { value: width },
      videoHeight: { value: height },
    })
    fireEvent.loadedMetadata(video)
    act(() =>
      resize(
        [
          {
            target: frame,
            contentRect: new DOMRectReadOnly(0, 0, 128, 90),
            borderBoxSize: [],
            contentBoxSize: [],
            devicePixelContentBoxSize: [],
          },
        ],
        {} as ResizeObserver
      )
    )
    expect(video).toHaveClass('object-contain')
    expect(container.querySelector('.studio-video-skin')).toHaveStyle(player)
  }
)

it('uses the decoded display ratio for rotated media and subsequent stream size changes', async () => {
  vi.mocked(fetch).mockResolvedValueOnce(
    Response.json({ width: 1280, height: 720, fps: 30 })
  )
  const { container } = render(<VideoJsPlayer src='/rotated.mp4' />)
  const frame = container.querySelector<HTMLElement>('.studio-video-frame')
  const video = container.querySelector('video')
  if (!video || !frame) throw new Error('Missing playback element')
  await waitFor(() =>
    expect(frame.style.getPropertyValue('--video-aspect')).toBe('1280 / 720')
  )
  Object.defineProperties(video, {
    videoWidth: { configurable: true, value: 720 },
    videoHeight: { configurable: true, value: 1280 },
  })
  fireEvent.loadedMetadata(video)
  expect(frame.style.getPropertyValue('--video-aspect')).toBe('720 / 1280')
  Object.defineProperty(video, 'videoWidth', { value: 1280 })
  fireEvent(video, new Event('resize'))
  expect(frame.style.getPropertyValue('--video-aspect')).toBe('1280 / 1280')
})

it('keeps the decoded ratio when the encoded dimensions arrive late', async () => {
  vi.mocked(fetch).mockResolvedValueOnce(
    Response.json({ width: 1280, height: 720, fps: 30 })
  )
  const { container } = render(<VideoJsPlayer src='/late.mp4' />)
  const video = container.querySelector('video')
  if (!video) throw new Error('Missing playback element')
  Object.defineProperties(video, {
    videoWidth: { value: 720 },
    videoHeight: { value: 1280 },
  })
  await act(async () => {
    fireEvent.loadedMetadata(video)
  })
  const frame = container.querySelector<HTMLElement>('.studio-video-frame')
  expect(frame?.style.getPropertyValue('--video-aspect')).toBe('720 / 1280')
})

it('resizes the real video skin for portrait metadata, a smaller area and source changes', async () => {
  const view = render(<VideoJsPlayer src='/first.mp4' />)
  const frame = view.container.firstElementChild as HTMLElement
  const video = view.container.querySelector('video')
  const skin = view.container.querySelector('.studio-video-skin')
  const resize = resizeCallbacks.get(frame)
  if (!video || !skin || !resize) {
    throw new Error('The real player and its size observer must be mounted')
  }
  Object.defineProperties(video, {
    videoWidth: { configurable: true, value: 720 },
    videoHeight: { configurable: true, value: 1280 },
  })
  fireEvent.loadedMetadata(video)
  act(() =>
    resize(
      [
        {
          target: frame,
          contentRect: new DOMRectReadOnly(0, 0, 640, 360),
          borderBoxSize: [],
          contentBoxSize: [],
          devicePixelContentBoxSize: [],
        },
      ],
      {} as ResizeObserver
    )
  )
  await waitFor(() =>
    expect(skin).toHaveStyle({ width: '202.5px', height: '360px' })
  )

  act(() =>
    resize(
      [
        {
          target: frame,
          contentRect: new DOMRectReadOnly(0, 0, 160, 120),
          borderBoxSize: [],
          contentBoxSize: [],
          devicePixelContentBoxSize: [],
        },
      ],
      {} as ResizeObserver
    )
  )
  expect(skin).toHaveStyle({ width: '128px', height: '120px' })

  const fullscreenDescriptor = Object.getOwnPropertyDescriptor(
    document,
    'fullscreenElement'
  )
  try {
    Object.defineProperty(document, 'fullscreenElement', {
      configurable: true,
      value: skin,
    })
    fireEvent(document, new Event('fullscreenchange'))
    expect(skin.getAttribute('style') ?? '').toBe('')

    Object.defineProperty(document, 'fullscreenElement', {
      configurable: true,
      value: null,
    })
    fireEvent(document, new Event('fullscreenchange'))
    expect(skin).toHaveStyle({ width: '128px', height: '120px' })
  } finally {
    if (fullscreenDescriptor) {
      Object.defineProperty(document, 'fullscreenElement', fullscreenDescriptor)
    } else {
      Reflect.deleteProperty(document, 'fullscreenElement')
    }
  }

  view.rerender(<VideoJsPlayer src='/second.mp4' />)
  const nextResize = resizeCallbacks.get(frame)
  if (!nextResize) {
    throw new Error('The source change must keep observing size')
  }
  act(() =>
    nextResize(
      [
        {
          target: frame,
          contentRect: new DOMRectReadOnly(0, 0, 160, 120),
          borderBoxSize: [],
          contentBoxSize: [],
          devicePixelContentBoxSize: [],
        },
      ],
      {} as ResizeObserver
    )
  )
  await waitFor(() =>
    expect(skin).toHaveStyle({ width: '160px', height: '90px' })
  )
})
