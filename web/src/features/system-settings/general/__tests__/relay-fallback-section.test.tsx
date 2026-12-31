import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { getSiteModels, getAllChannels } from '@/features/channels/api'
import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { RelayFallbackSection } from '../relay-fallback-section'

vi.mock('@/features/channels/api', () => ({
  getSiteModels: vi.fn(),
  getAllChannels: vi.fn(),
}))
vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

const clients: QueryClient[] = []

function renderFallback(chatModels = '', legacyModels = '') {
  vi.mocked(getAllChannels).mockResolvedValue({
    success: true,
    data: { items: [{ id: 17, name: 'Primary provider' }] },
  } as Awaited<ReturnType<typeof getAllChannels>>)
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  })
  clients.push(client)
  const actions = document.createElement('div')
  document.body.append(actions)
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <RelayFallbackSection
          defaultValues={{
            enable_fallback: true,
            fallback_models: legacyModels,
            fallback_chat_models: chatModels,
            fallback_image_models: '',
            fallback_tts_models: '',
            fallback_stt_models: '',
            fallback_video_models: '',
            fallback_system_prompt: '',
            fallback_excluded_channels: '',
            first_token_timeout_seconds: 10,
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
}

function mockModels() {
  vi.mocked(getSiteModels).mockResolvedValue({
    success: true,
    data: [
      { id: 'site-alpha', display_name: 'Alpha Model' },
      { id: 'site-beta', display_name: '' },
    ],
  })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
}

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

describe('Relay fallback model selectors', () => {
  it('saves the excluded provider ID without changing the selected fallback models', async () => {
    mockModels()
    renderFallback('site-alpha')
    const user = userEvent.setup()
    await user.click(
      screen.getByRole('combobox', {
        name: 'Channels excluded from relay fallback',
      })
    )
    await user.click(
      await screen.findByRole('option', { name: 'Primary provider (#17)' })
    )
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: { 'relay_fallback_setting.fallback_excluded_channels': '17' },
      })
    )
    expect(api.put).toHaveBeenCalledOnce()
  })
  it('replaces the legacy selector with its effective chat models and migrates them atomically on save', async () => {
    mockModels()
    renderFallback('', 'retired,site-beta')
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', {
      name: 'Chat Fallback Models',
    })
    expect(
      screen.queryByRole('combobox', {
        name: 'General Fallback Models (Legacy)',
      })
    ).not.toBeInTheDocument()
    expect(screen.getByText('retired')).toBeVisible()
    await user.type(input, 'Alpha')
    await user.click(await screen.findByRole('option', { name: 'Alpha Model' }))
    const chips = input.closest('[data-slot="combobox-chips"]')
    expect(chips).toHaveTextContent('retiredsite-betaAlpha Model')
    await user.keyboard('{Escape}')
    expect(chips).toHaveTextContent('retiredsite-betaAlpha Model')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: {
          'relay_fallback_setting.fallback_models': '',
          'relay_fallback_setting.fallback_chat_models':
            'retired,site-beta,site-alpha',
        },
      })
    )
    expect(api.put).toHaveBeenCalledOnce()
  })
  it('clears inherited chat models without letting a hidden legacy list become active again', async () => {
    mockModels()
    renderFallback('', 'site-beta')
    const user = userEvent.setup()
    await user.click(
      screen.getByRole('combobox', { name: 'Chat Fallback Models' })
    )
    await user.keyboard('{Backspace}{Escape}')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: { 'relay_fallback_setting.fallback_models': '' },
      })
    )
  })
  it('retains the inherited list and retries the same atomic migration after a rejected save', async () => {
    mockModels()
    vi.mocked(api.put).mockResolvedValueOnce({
      data: { success: false, message: 'Save rejected' },
    })
    renderFallback('', 'retired,site-beta')
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(api.put).toHaveBeenCalledOnce())
    expect(screen.getByText('retired')).toBeVisible()
    expect(screen.getByText('site-beta')).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(2))
    expect(api.put).toHaveBeenLastCalledWith('/api/option/bulk', {
      options: {
        'relay_fallback_setting.fallback_models': '',
        'relay_fallback_setting.fallback_chat_models': 'retired,site-beta',
      },
    })
  })
  it('keeps the explicit chat list instead of merging in retired legacy models', async () => {
    mockModels()
    renderFallback('site-alpha', 'site-beta')
    expect(await screen.findByText('Alpha Model')).toBeVisible()
    expect(screen.queryByText('site-beta')).not.toBeInTheDocument()
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: { 'relay_fallback_setting.fallback_models': '' },
      })
    )
  })
  it('shows site display names and saves selected model IDs in priority order', async () => {
    mockModels()
    renderFallback('site-beta')
    const user = userEvent.setup()
    const input = screen.getByRole('combobox', { name: 'Chat Fallback Models' })

    await user.click(input)
    await user.click(await screen.findByRole('option', { name: 'Alpha Model' }))
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: {
          'relay_fallback_setting.fallback_chat_models': 'site-beta,site-alpha',
        },
      })
    )
    expect(getSiteModels).toHaveBeenCalledOnce()
  })

  it('keeps retired IDs visible and accepts a custom ID when the site catalogue is empty', async () => {
    vi.mocked(getSiteModels).mockResolvedValue({ success: true, data: [] })
    renderFallback('retired-model')
    expect(screen.getByText('retired-model')).toBeVisible()

    const user = userEvent.setup()
    const input = screen.getByRole('combobox', {
      name: 'Image Fallback Models',
    })
    await user.click(input)
    await user.type(input, 'custom-image,')
    await user.keyboard('{Escape}')

    expect(screen.getByText('custom-image')).toBeVisible()
    expect(
      screen.getByRole('combobox', { name: 'Video Fallback Models' })
    ).toBeEnabled()
  })

  it('saves a changed first token timeout and disables it with zero', async () => {
    mockModels()
    renderFallback()
    const user = userEvent.setup()
    const timeout = screen.getByLabelText('First Token Timeout (Seconds)')
    expect(timeout).toHaveValue(10)
    await user.clear(timeout)
    await user.type(timeout, '0')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: { 'relay_fallback_setting.first_token_timeout_seconds': 0 },
      })
    )
  })

  it('shows a catalogue error while retaining configured IDs', async () => {
    vi.mocked(getSiteModels).mockRejectedValue(new Error('offline'))
    renderFallback('retired-model')
    const user = userEvent.setup()

    await user.click(
      screen.getByRole('combobox', {
        name: 'STT (Audio Transcription) Fallback Models',
      })
    )

    expect(await screen.findByText('Failed to load models')).toBeVisible()
    expect(screen.getByText('retired-model')).toBeVisible()
  })
})
