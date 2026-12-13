import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { OAuthSection } from '../oauth-section'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useBlocker: () => ({ status: 'idle' }),
}))
afterEach(() => {
  cleanup()
  document.body.replaceChildren()
  vi.restoreAllMocks()
})
test('enabling Discord with new credentials commits together and keeps the secret out of the shared options cache', async () => {
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  client.setQueryData(['system-options'], { success: true, data: [] })
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
  const actions = document.createElement('div')
  document.body.append(actions)
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={actions}>
        <OAuthSection
          serverAddress='https://example.org'
          defaultValues={{
            GitHubOAuthEnabled: false,
            GitHubClientId: '',
            GitHubClientSecret: '',
            'discord.enabled': false,
            'discord.client_id': '',
            'discord.client_secret': '',
            'oidc.enabled': false,
            'oidc.display_name': '',
            'oidc.client_id': '',
            'oidc.client_secret': '',
            'oidc.well_known': '',
            'oidc.authorization_endpoint': '',
            'oidc.token_endpoint': '',
            'oidc.user_info_endpoint': '',
            TelegramOAuthEnabled: false,
            TelegramBotToken: '',
            TelegramBotName: '',
            LinuxDOOAuthEnabled: false,
            LinuxDOClientId: '',
            LinuxDOClientSecret: '',
            LinuxDOMinimumTrustLevel: '0',
            WeChatAuthEnabled: false,
            WeChatServerAddress: '',
            WeChatServerToken: '',
            WeChatAccountQRCodeImageURL: '',
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Discord' }))
  await user.click(screen.getByRole('switch', { name: 'Enable Discord OAuth' }))
  await user.type(
    screen.getByPlaceholderText('Your Discord OAuth Client ID'),
    'id'
  )
  const secret = screen.getByPlaceholderText('Your Discord OAuth Client Secret')
  await user.type(secret, 'fixture-secret')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
      options: {
        'discord.enabled': true,
        'discord.client_id': 'id',
        'discord.client_secret': 'fixture-secret',
      },
    })
  )
  expect(api.put).toHaveBeenCalledOnce()
  expect(secret).toHaveValue('')
  expect(JSON.stringify(client.getQueryData(['system-options']))).not.toContain(
    'fixture-secret'
  )
  client.clear()
})
