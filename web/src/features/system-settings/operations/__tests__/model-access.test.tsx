import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { PlaygroundSettingsSection } from '../playground-settings-section'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderAccess(enabled: boolean) {
  vi.spyOn(api, 'get').mockImplementation(async (_, config) => ({
    data: {
      success: true,
      data:
        config?.params?.scope === 'site'
          ? [{ id: 'chat-a', display_name: 'Alpha' }]
          : [],
    },
  }))
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const client = new QueryClient()
  client.setQueryData(['status'], {
    discord_oauth: enabled,
    discord_client_id: 'fixture',
  })
  const actions = document.createElement('div')
  const view = render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <PlaygroundSettingsSection
          defaultValues={{
            promptOptimizerModel: 'optimizer',
            studioEnabled: false,
            discordBotEnabled: enabled,
            studioDiscordGateModels: 'legacy',
            studioDiscordGateInviteUrl: 'https://discord.gg/example',
            studioDiscordGateGuildId: '123456789012345678',
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  view.container.append(actions)
}

it('saves site model IDs and a regex with the existing guild even when Studio is off', async () => {
  renderAccess(true)
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Model Access' }))
  await user.click(screen.getByRole('combobox', { name: 'Models' }))
  await user.click(await screen.findByRole('option', { name: 'Alpha' }))
  await user.keyboard('{Escape}')
  await user.type(screen.getByRole('textbox', { name: 'Regex' }), '^premium-')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  expect(vi.mocked(api.put).mock.calls[0][1]).toMatchObject({
    options: {
      'playground_setting.studio_discord_gate_models': 'legacy, chat-a',
      'playground_setting.studio_discord_gate_regex': '^premium-',
      'playground_setting.studio_discord_gate_invite_url':
        'https://discord.gg/example',
      'playground_setting.studio_discord_gate_guild_id': '123456789012345678',
    },
  })
})

it('allows removing an existing condition while the bot is disabled', async () => {
  renderAccess(false)
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Model Access' }))
  expect(screen.getByRole('textbox', { name: 'Regex' })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Clear' }))
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  expect(vi.mocked(api.put).mock.calls[0][1]).toMatchObject({
    options: {
      'playground_setting.studio_discord_gate_models': '',
      'playground_setting.studio_discord_gate_regex': '',
    },
  })
})
