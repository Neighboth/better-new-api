import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import * as systemSettingsAPI from '../../api'
import { SettingsPageProvider } from '../../components/settings-page-context'
import { DiscordBotSettingsSection } from '../discord-bot-settings-section'

vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
  updateSystemOptionsBulk: vi.fn(),
}))

const actionContainers: HTMLDivElement[] = []

afterEach(() => {
  actionContainers.splice(0).forEach((container) => container.remove())
  vi.clearAllMocks()
})

test('saves the configured Discord channel IDs and video model toggle', async () => {
  vi.mocked(systemSettingsAPI.updateSystemOption).mockResolvedValue({
    success: true,
    message: 'saved',
  })

  const actionsContainer = document.createElement('div')
  document.body.append(actionsContainer)
  actionContainers.push(actionsContainer)
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={queryClient}>
      <SettingsPageProvider actionsContainer={actionsContainer}>
        <DiscordBotSettingsSection
          defaultValues={{ enabled: true, botToken: 'configured-token' }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )

  fireEvent.change(screen.getByRole('textbox', { name: 'Chat Channel ID' }), {
    target: { value: 'chat-channel' },
  })
  fireEvent.change(screen.getByRole('textbox', { name: 'Image Channel ID' }), {
    target: { value: 'image-channel' },
  })
  fireEvent.change(screen.getByRole('textbox', { name: 'Video Channel ID' }), {
    target: { value: 'video-channel' },
  })
  fireEvent.change(
    screen.getByRole('textbox', { name: 'Discord Video Model' }),
    {
      target: { value: 'video-model' },
    }
  )
  fireEvent.click(
    screen.getByRole('switch', { name: 'Enable Discord Video Generation' })
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))

  await waitFor(() =>
    expect(systemSettingsAPI.updateSystemOption).toHaveBeenCalled()
  )
  const savedOptions = vi
    .mocked(systemSettingsAPI.updateSystemOption)
    .mock.calls.map(([request]) => request)
  expect(savedOptions).toEqual(
    expect.arrayContaining([
      { key: 'discord_bot.chat_channel_id', value: 'chat-channel' },
      { key: 'discord_bot.image_channel_id', value: 'image-channel' },
      { key: 'discord_bot.video_channel_id', value: 'video-channel' },
      { key: 'discord_bot.video_model', value: 'video-model' },
      { key: 'discord_bot.video_enabled', value: 'true' },
    ])
  )

  view.unmount()
  queryClient.clear()
})
