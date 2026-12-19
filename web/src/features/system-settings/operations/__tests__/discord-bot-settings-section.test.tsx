import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import * as systemSettingsAPI from '../../api'
import { SettingsPageProvider } from '../../components/settings-page-context'
import { DiscordBotSettingsSection } from '../discord-bot-settings-section'

vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
  updateSystemOptionsBulk: vi.fn(),
}))

const actionContainers: HTMLDivElement[] = []

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  actionContainers.splice(0).forEach((container) => container.remove())
  vi.clearAllMocks()
})

function renderBot(oauthEnabled: boolean, tokenConfigured = true) {
  vi.spyOn(api, 'get').mockImplementation(async (_, config) => ({
    data: {
      success: true,
      data:
        config?.params?.scope === 'site'
          ? [{ id: 'video-model', display_name: 'Video Label' }]
          : [],
    },
  }))
  vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mockResolvedValue({
    success: true,
    message: 'saved',
  })

  const actionsContainer = document.createElement('div')
  document.body.append(actionsContainer)
  actionContainers.push(actionsContainer)
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <SettingsPageProvider actionsContainer={actionsContainer}>
        <DiscordBotSettingsSection
          defaultValues={{
            enabled: true,
            oauthEnabled,
            tokenConfigured,
            imageModel: 'saved-image',
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )

  return queryClient
}

test('blocks a stale bot switch when Discord OAuth is off', () => {
  const client = renderBot(false)
  const toggle = screen.getByRole('switch', {
    name: 'Enable Built-in Discord Bot',
  })
  expect(toggle).toHaveAttribute('aria-disabled', 'true')
  fireEvent.click(toggle)
  expect(toggle).not.toBeChecked()
  expect(screen.getByRole('alert')).toHaveTextContent(
    /Discord OAuth Login is currently disabled/
  )
  client.clear()
})

test('requires the first token, then submits token and enable together and clears the input', async () => {
  const client = renderBot(true, false)
  fireEvent.change(screen.getByRole('textbox', { name: 'Bot Name' }), {
    target: { value: 'Bot' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  expect(
    await screen.findByText('Bot token is required when the bot is enabled')
  ).toBeVisible()
  expect(systemSettingsAPI.updateSystemOptionsBulk).not.toHaveBeenCalled()
  const token = screen.getByLabelText('Discord Bot Token')
  fireEvent.change(token, { target: { value: 'new-fixture' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(token).toHaveValue(''))
  expect(systemSettingsAPI.updateSystemOptionsBulk).toHaveBeenCalledWith(
    expect.objectContaining({
      'discord_bot.enabled': 'true',
      'discord_bot.token': 'new-fixture',
    })
  )
  client.clear()
})

test('saves channel IDs, configured model ID and video toggle together without replacing a stored token', async () => {
  const queryClient = renderBot(true)
  expect(screen.getByText(/DISCORD_RELAY_API_KEY/)).toBeVisible()
  expect(screen.getByText(/discord-bot:<Discord ID>/)).toBeVisible()
  const user = userEvent.setup()
  fireEvent.change(screen.getByRole('textbox', { name: 'Chat Channel ID' }), {
    target: { value: 'chat-channel' },
  })
  fireEvent.change(screen.getByRole('textbox', { name: 'Image Channel ID' }), {
    target: { value: 'image-channel' },
  })
  fireEvent.change(screen.getByRole('textbox', { name: 'Video Channel ID' }), {
    target: { value: 'video-channel' },
  })
  expect(screen.getByText('saved-image')).toBeVisible()
  await user.click(
    screen.getByRole('combobox', { name: 'Discord Video Model' })
  )
  await user.click(await screen.findByRole('option', { name: 'Video Label' }))
  await user.keyboard('{Escape}')
  fireEvent.click(
    screen.getByRole('switch', { name: 'Enable Discord Video Generation' })
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))

  await waitFor(() =>
    expect(systemSettingsAPI.updateSystemOptionsBulk).toHaveBeenCalledOnce()
  )
  const saved = vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mock
    .calls[0][0]
  expect(saved).toMatchObject({
    'discord_bot.chat_channel_id': 'chat-channel',
    'discord_bot.image_channel_id': 'image-channel',
    'discord_bot.video_channel_id': 'video-channel',
    'discord_bot.video_enabled': 'true',
    'discord_bot.video_model': 'video-model',
    'discord_bot.image_model': 'saved-image',
  })
  expect(Object.hasOwn(saved, 'discord_bot.token')).toBe(false)
  queryClient.clear()
})
