import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ComponentProps } from 'react'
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

function renderBot(
  oauthEnabled: boolean,
  tokenConfigured = true,
  guildId = '',
  extra: Partial<
    ComponentProps<typeof DiscordBotSettingsSection>['defaultValues']
  > = {},
  get?: typeof api.get
) {
  vi.spyOn(api, 'get').mockImplementation(
    get ??
      (async (path, config) => {
        if (config?.params?.scope === 'site') {
          return {
            data: {
              success: true,
              data: [{ id: 'video-model', display_name: 'Video Label' }],
            },
          }
        }
        const data = String(path).endsWith('/channels')
          ? [
              { id: 'chat-channel', name: 'Chat lounge' },
              { id: 'image-channel', name: 'Image studio' },
              { id: 'video-channel', name: 'Video studio' },
            ]
          : []
        return { data: { success: true, data } }
      })
  )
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
            guildId,
            ...extra,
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

test('keeps selectors disabled while loading and explains empty and unavailable selections by name', async () => {
  let resolve!: (value: unknown) => void
  const pending = new Promise((done) => {
    resolve = done
  })
  const client = renderBot(
    true,
    true,
    '123456789012345678',
    { chatChannelId: 'deleted-channel', chatRoleIds: 'deleted-role' },
    vi.fn().mockImplementation(() => pending)
  )
  expect(
    screen.getByRole('combobox', { name: 'Chat Channel ID' })
  ).toBeDisabled()
  expect(
    screen.getAllByText('Loading Discord resources...').length
  ).toBeGreaterThan(0)
  resolve({ data: { success: true, data: [] } })
  await waitFor(() =>
    expect(
      screen.getByRole('combobox', { name: 'Chat Channel ID' })
    ).not.toBeDisabled()
  )
  expect(
    screen.getByRole('combobox', { name: 'Chat Channel ID' })
  ).toHaveTextContent('Selected channel is unavailable')
  expect(screen.queryByText('deleted-channel')).not.toBeInTheDocument()
  expect(screen.queryByText('deleted-role')).not.toBeInTheDocument()
  expect(
    screen.getAllByText('No accessible channels in this server').length
  ).toBeGreaterThan(0)
  expect(
    screen.getAllByText('No accessible roles in this server').length
  ).toBeGreaterThan(0)
  client.clear()
})

test.each([
  [
    'DISCORD_PERMISSION_DENIED',
    'The bot cannot access this server or lacks permission',
  ],
  [
    'DISCORD_UNAVAILABLE',
    'Discord resources could not be loaded. Check the server and bot permissions, then retry.',
  ],
])(
  'explains %s API failures and allows retry without manual IDs',
  async (code, message) => {
    const get = vi.fn().mockResolvedValue({ data: { success: false, code } })
    const client = renderBot(true, true, '123456789012345678', {}, get)
    await waitFor(() =>
      expect(screen.getAllByText(message).length).toBeGreaterThan(0)
    )
    expect(
      screen.getByRole('combobox', { name: 'Chat Channel ID' })
    ).toBeDisabled()
    get.mockResolvedValue({
      data: {
        success: true,
        data: [{ id: 'named', name: 'Restored channel' }],
      },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(
        screen.getByRole('combobox', { name: 'Chat Channel ID' })
      ).not.toBeDisabled()
    )
    const user = userEvent.setup()
    await user.click(screen.getByRole('combobox', { name: 'Chat Channel ID' }))
    expect(
      await screen.findByRole('option', {
        name: 'Restored channel',
      })
    ).toBeVisible()
    client.clear()
  }
)

test('ignores a late response from the previous guild and clears its selections', async () => {
  let resolveOld!: (value: unknown) => void
  const oldResponse = new Promise((done) => {
    resolveOld = done
  })
  const get = vi.fn().mockImplementation((_path, config) => {
    if (config?.params?.guild_id === '123456789012345678') return oldResponse
    return Promise.resolve({
      data: {
        success: true,
        data: [{ id: 'new', name: 'New server resource' }],
      },
    })
  })
  const client = renderBot(
    true,
    true,
    '123456789012345678',
    { chatChannelId: 'old', videoEnabled: true },
    get
  )
  fireEvent.change(
    screen.getByRole('textbox', { name: 'Discord Server ID (Guild ID)' }),
    { target: { value: '223456789012345678' } }
  )
  await waitFor(() =>
    expect(
      screen.getByRole('combobox', { name: 'Chat Channel ID' })
    ).not.toBeDisabled()
  )
  resolveOld({
    data: { success: true, data: [{ id: 'old', name: 'Old server resource' }] },
  })
  await waitFor(() =>
    expect(
      client.getQueryData(['discord-bot', 'channels', '123456789012345678'])
    ).toBeDefined()
  )
  expect(
    screen.getByRole('combobox', { name: 'Chat Channel ID' })
  ).toHaveTextContent('Not set')
  expect(
    screen.getByRole('switch', { name: 'Enable Discord Video Generation' })
  ).not.toBeChecked()
  const user = userEvent.setup()
  await user.click(screen.getByRole('combobox', { name: 'Chat Channel ID' }))
  expect(
    await screen.findByRole('option', {
      name: 'New server resource',
    })
  ).toBeVisible()
  expect(
    screen.queryByRole('option', { name: 'Old server resource' })
  ).not.toBeInTheDocument()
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
  const queryClient = renderBot(true, true, '123456789012345678')
  expect(screen.getByText(/no manual API key/i)).toBeVisible()
  const user = userEvent.setup()
  for (const [label, name] of [
    ['Chat Channel ID', 'Chat lounge'],
    ['Image Channel ID', 'Image studio'],
    ['Video Channel ID', 'Video studio'],
  ]) {
    await waitFor(() =>
      expect(screen.getByRole('combobox', { name: label })).not.toBeDisabled()
    )
    await user.click(screen.getByRole('combobox', { name: label }))
    await user.click(await screen.findByRole('option', { name }))
    expect(screen.getByRole('combobox', { name: label })).toHaveTextContent(
      name
    )
  }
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

test('without a guild disables named resource selectors and video but leaves token editable', () => {
  const client = renderBot(true)
  expect(
    screen.queryByRole('textbox', { name: 'Chat Channel ID' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('textbox', { name: 'Chat Allowed Roles' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByRole('combobox', { name: 'Chat Channel ID' })
  ).toBeDisabled()
  expect(
    screen.getByRole('combobox', { name: 'Chat Allowed Roles' })
  ).toBeDisabled()
  expect(
    screen.getByRole('switch', { name: 'Enable Discord Video Generation' })
  ).toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByLabelText('Discord Bot Token')).not.toBeDisabled()
  expect(
    screen.getByRole('combobox', { name: 'Default Language' })
  ).toHaveTextContent('English')
  expect(
    screen.getByRole('heading', { name: 'Role Permissions' })
  ).toBeVisible()
  expect(api.get).not.toHaveBeenCalledWith(
    expect.stringMatching(/discord-bot\/(channels|roles)/),
    expect.anything()
  )
  client.clear()
})
