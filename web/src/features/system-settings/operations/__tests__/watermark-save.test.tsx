import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { VideoWatermarkDesigner } from '../video-watermark-designer'

beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
    createLinearGradient: () => ({ addColorStop: vi.fn() }),
    fillRect: vi.fn(),
    beginPath: vi.fn(),
    moveTo: vi.fn(),
    lineTo: vi.fn(),
    stroke: vi.fn(),
    save: vi.fn(),
    restore: vi.fn(),
    translate: vi.fn(),
    rotate: vi.fn(),
    fillText: vi.fn(),
    drawImage: vi.fn(),
    measureText: () => ({ width: 80 }),
  } as unknown as CanvasRenderingContext2D)
  vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockReturnValue(
    'data:image/png;base64,cG5n'
  )
  vi.spyOn(api, 'get').mockResolvedValue({ data: { success: true, data: [] } })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderDesigner(config = '{"text":"Site label"}') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  let save: (() => Promise<boolean>) | null = null
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={null}>
        <VideoWatermarkDesigner
          defaultEnabled
          defaultConfigRaw={config}
          onRegisterSave={(callback) => {
            save = callback
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  return {
    save: () => {
      if (!save) throw new Error('Save is not registered')
      return save()
    },
    client,
  }
}

it('uses compact, described exemption controls and saves only site IDs alongside retired selections', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockImplementation(async (url, config) => ({
    data: {
      success: true,
      data:
        url === '/api/channel/models' && config?.params?.scope === 'site'
          ? [
              { id: 'site-video', display_name: ' Studio Video ' },
              { id: 'unnamed', display_name: '  ' },
            ]
          : [],
    },
  }))
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: { text_file: 'stamp_text_0123456789abcdef0123456789abcdef.png' },
    },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const view = renderDesigner(
    '{"text":"Site label","exempt_models":["retired"]}'
  )
  await user.click(screen.getByRole('button', { name: 'Watermark Exemptions' }))
  for (const name of [
    'Watermark-Free Models',
    'Watermark-Free User Groups',
    'Watermark-Free Users',
  ]) {
    const input = screen.getByRole('combobox', { name })
    expect(input).toHaveAccessibleDescription()
    expect(input.closest('[data-slot="combobox-chips"]')).toHaveClass(
      'min-h-10',
      'flex-wrap',
      'w-full'
    )
  }
  expect(screen.getByText('retired')).toBeVisible()
  await user.click(
    screen.getByRole('combobox', { name: 'Watermark-Free Models' })
  )
  expect(await screen.findByRole('option', { name: 'unnamed' })).toBeVisible()
  await user.click(await screen.findByRole('option', { name: 'Studio Video' }))
  await user.keyboard('{Escape}')
  await act(async () => {
    await view.save()
  })
  expect(put).toHaveBeenCalledOnce()
  const payload = put.mock.calls[0][1] as { options: Record<string, string> }
  expect(
    JSON.parse(payload.options['video_storage_setting.watermark_config'])
      .exempt_models
  ).toEqual(['retired', 'site-video'])
  view.client.clear()
})

it('a rejected render never commits new settings or reports a successful save', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: 'storage unavailable' },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const view = renderDesigner()
  let saved = true
  await act(async () => {
    saved = await view.save()
  })
  expect(post).toHaveBeenCalledOnce()
  expect(put).not.toHaveBeenCalled()
  expect(saved).toBe(false)
  view.client.clear()
})

it('a successful render commits the returned immutable manifest, not a live fixed filename', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        logo_file: '',
        text_file: 'stamp_text_0123456789abcdef0123456789abcdef.png',
        combined_file: '',
      },
    },
  })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const view = renderDesigner()
  await act(async () => {
    await view.save()
  })
  expect(put).toHaveBeenCalledOnce()
  const payload = put.mock.calls[0][1] as { options: Record<string, string> }
  expect(
    JSON.parse(payload.options['video_storage_setting.watermark_config'])
  ).toMatchObject({
    text: 'Site label',
    text_file: 'stamp_text_0123456789abcdef0123456789abcdef.png',
  })
  view.client.clear()
})

it('while a render is pending the save button is disabled and a second registered save is refused', async () => {
  let finish: (value: unknown) => void = () => {}
  const post = vi.spyOn(api, 'post').mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const view = renderDesigner()
  let first: Promise<boolean>
  act(() => {
    first = view.save()
  })
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Save Watermark' })
    ).toBeDisabled()
  )
  let second = true
  await act(async () => {
    second = await view.save()
  })
  expect(second).toBe(false)
  expect(post).toHaveBeenCalledOnce()
  await act(async () => {
    finish({
      data: {
        success: true,
        data: { text_file: 'stamp_text_0123456789abcdef0123456789abcdef.png' },
      },
    })
    await first
  })
  view.client.clear()
})

it('reset clears the design and commits empty references without invoking render deletion', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const view = renderDesigner()
  fireEvent.click(screen.getByRole('button', { name: 'Reset all to defaults' }))
  await act(async () => {
    await view.save()
  })
  expect(post).not.toHaveBeenCalled()
  const payload = put.mock.calls[0][1] as {
    options: Record<string, string | boolean>
  }
  expect(payload.options['video_storage_setting.watermark_enabled']).toBe(false)
  expect(
    JSON.parse(
      String(payload.options['video_storage_setting.watermark_config'])
    )
  ).toMatchObject({
    logo_url: '',
    text: '',
    logo_file: '',
    text_file: '',
    combined_file: '',
  })
  view.client.clear()
})
