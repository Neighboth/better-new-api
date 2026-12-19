import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import type { AuthSettings } from '../../types'
import { PublicAuthLimitsSection } from '../public-auth-limits-section'

vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
  updateSystemOptionsBulk: vi.fn(),
}))

const systemSettingsAPI = await import('../../api')

afterEach(() => vi.clearAllMocks())

describe('PublicAuthLimitsSection', () => {
  test('saves configurable limits and disabled state in one settings update', async () => {
    vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mockResolvedValue({
      success: true,
      message: 'saved',
    })
    const settings = {
      'public_auth_setting.mail_global_hourly_enabled': true,
      'public_auth_setting.mail_global_hourly_limit': 300,
      'public_auth_setting.mail_ip_daily_enabled': true,
      'public_auth_setting.mail_ip_daily_limit': 20,
      'public_auth_setting.register_global_hourly_enabled': true,
      'public_auth_setting.register_global_hourly_limit': 100,
      'public_auth_setting.register_ip_daily_enabled': true,
      'public_auth_setting.register_ip_daily_limit': 8,
      'public_auth_setting.recipient_cooldown_enabled': true,
      'public_auth_setting.recipient_cooldown_seconds': 60,
      'public_auth_setting.recipient_daily_enabled': true,
      'public_auth_setting.recipient_daily_limit': 5,
      'public_auth_setting.email_verification_rate_enabled': true,
      'public_auth_setting.email_verification_rate_max': 2,
      'public_auth_setting.email_verification_rate_window_seconds': 30,
      'public_auth_setting.email_verification_daily_enabled': true,
      'public_auth_setting.email_verification_daily_max': 20,
    } as AuthSettings
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={queryClient}>
        <PublicAuthLimitsSection settings={settings} />
      </QueryClientProvider>
    )

    fireEvent.click(
      screen.getByRole('switch', { name: 'Enable Global mail requests' })
    )
    fireEvent.change(screen.getByLabelText('Requests per hour'), {
      target: { value: '450' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save settings' }))

    await waitFor(() =>
      expect(systemSettingsAPI.updateSystemOptionsBulk).toHaveBeenCalledTimes(1)
    )
    expect(
      vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mock.calls[0][0]
    ).toMatchObject({
      'public_auth_setting.mail_global_hourly_enabled': false,
      'public_auth_setting.mail_global_hourly_limit': 450,
      'public_auth_setting.register_ip_daily_limit': 8,
      'public_auth_setting.email_verification_rate_window_seconds': 30,
    })

    view.unmount()
    queryClient.clear()
  })
})
