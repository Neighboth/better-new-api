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

const resizeCallbacks = new Map<Element, ResizeObserverCallback>()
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
  Object.defineProperty(HTMLMediaElement.prototype, 'audioTracks', {
    configurable: true,
    value: Object.assign([], {
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  })
  Object.defineProperty(HTMLMediaElement.prototype, 'videoTracks', {
    configurable: true,
    value: Object.assign([], {
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  })
})
afterEach(() => {
  resizeCallbacks.clear()
  vi.unstubAllGlobals()
  Reflect.deleteProperty(HTMLMediaElement.prototype, 'audioTracks')
  Reflect.deleteProperty(HTMLMediaElement.prototype, 'videoTracks')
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
  await user.click(trigger)
  const modal = await screen.findByRole('dialog', { name })
  const video = modal.querySelector('.studio-video-skin video')
  expect(video).toHaveAttribute('src', '/clip.mp4')
  expect(video).toHaveClass('object-contain')
  expect(video).not.toHaveAttribute('autoplay')
  await user.click(within(modal).getByRole('button', { name: 'Close' }))
  await waitFor(() => expect(trigger).toHaveFocus())
  expect(video).not.toBeInTheDocument()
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
  expect(skin).toHaveStyle({ width: '67.5px', height: '120px' })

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
    expect(skin).toHaveStyle({ width: '67.5px', height: '120px' })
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
