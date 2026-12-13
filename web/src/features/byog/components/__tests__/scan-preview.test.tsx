import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'

import { ClientPage } from '../client-page'

it.each(['play', 'cancel'])(
  'releases the screen even if closed during permission (%s)',
  async (action) => {
    const original = Object.getOwnPropertyDescriptor(navigator, 'mediaDevices')
    const stop = vi.fn()
    const stream = { getTracks: () => [{ stop }] }
    let allow!: () => void
    const permission = new Promise<void>((resolve) => {
      allow = resolve
    })
    Object.defineProperty(navigator, 'mediaDevices', {
      configurable: true,
      value: {
        getDisplayMedia: async () => {
          await permission
          return stream
        },
      },
    })
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined)
    try {
      const user = userEvent.setup()
      render(
        <ThemeProvider>
          <ClientPage />
        </ThemeProvider>
      )
      await user.click(screen.getByRole('button', { name: 'QR Kod Tara' }))
      const dialog = within(await screen.findByRole('dialog'))
      await user.click(dialog.getByRole('tab', { name: 'Ekran' }))
      await user.click(
        dialog.getByRole('button', { name: 'Ekranı Paylaş & Tara' })
      )
      const video = dialog.getByRole('tabpanel').querySelector('video')
      if (action === 'cancel') await user.keyboard('{Escape}')
      allow()
      if (action === 'play') {
        await waitFor(() => expect(video?.srcObject).toBe(stream))
        expect(video).not.toHaveClass('hidden')
        await user.keyboard('{Escape}')
      }
      await waitFor(() => expect(stop).toHaveBeenCalledOnce())
    } finally {
      vi.restoreAllMocks()
      if (original) Object.defineProperty(navigator, 'mediaDevices', original)
      else Reflect.deleteProperty(navigator, 'mediaDevices')
    }
  }
)

it.each(['Kamera', 'Ekran'])(
  'keeps all edges of the QR source in the %s preview',
  async (tab) => {
    const user = userEvent.setup()
    render(
      <ThemeProvider>
        <ClientPage />
      </ThemeProvider>
    )
    await user.click(screen.getByRole('button', { name: 'QR Kod Tara' }))
    const dialog = within(await screen.findByRole('dialog'))
    const source = dialog.getByRole('tab', { name: tab })
    await user.click(source)
    expect(source).toHaveAttribute('aria-selected', 'true')
    const preview = dialog.getByRole('tabpanel').querySelector('video')
    expect(preview).toHaveClass('object-contain')
    expect(preview).not.toHaveClass('object-cover')
    expect(preview).toHaveAttribute('playsinline')
    await user.keyboard('{Escape}')
  }
)
