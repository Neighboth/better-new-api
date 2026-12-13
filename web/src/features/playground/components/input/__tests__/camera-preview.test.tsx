import { render, screen, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

import { PlaygroundCameraDialog } from '../playground-camera-dialog'

it('reserves space for Capture below the live preview on a short screen', async () => {
  const original = Object.getOwnPropertyDescriptor(navigator, 'mediaDevices')
  const stop = vi.fn()
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    value: {
      getUserMedia: async () => ({
        getTracks: () => [{ stop }],
        getVideoTracks: () => [],
      }),
    },
  })
  try {
    const view = render(
      <PlaygroundCameraDialog open onCapture={vi.fn()} onOpenChange={vi.fn()} />
    )
    const dialog = await screen.findByRole('dialog')
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Capture' })).toBeEnabled()
    )
    expect(dialog).toHaveClass('flex-col', 'overflow-y-auto')
    expect(dialog.querySelector('video')).toHaveClass(
      'object-contain',
      'min-h-0'
    )
    view.unmount()
    expect(stop).toHaveBeenCalledOnce()
  } finally {
    if (original) Object.defineProperty(navigator, 'mediaDevices', original)
    else Reflect.deleteProperty(navigator, 'mediaDevices')
  }
})
