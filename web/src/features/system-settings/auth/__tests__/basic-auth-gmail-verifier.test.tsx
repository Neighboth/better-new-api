import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { BasicAuthSection } from '../basic-auth-section'

vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
  updateSystemOptionsBulk: vi.fn(),
}))

const systemSettingsAPI = await import('../../api')
const actionContainers: HTMLDivElement[] = []

afterEach(() => {
  actionContainers.splice(0).forEach((container) => container.remove())
  vi.clearAllMocks()
})

describe('BasicAuthSection Gmail verifier', () => {
  test('saves the Gmail recipient verifier switch as an option', async () => {
    vi.mocked(systemSettingsAPI.updateSystemOption).mockResolvedValue({
      success: true,
      message: '',
    })
    const container = document.createElement('div')
    document.body.append(container)
    actionContainers.push(container)
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    render(
      <QueryClientProvider client={queryClient}>
        <SettingsPageProvider actionsContainer={container}>
          <BasicAuthSection
            defaultValues={{
              PasswordLoginEnabled: true,
              PasswordRegisterEnabled: true,
              EmailVerificationEnabled: false,
              RegisterEnabled: true,
              EmailDomainRestrictionEnabled: false,
              EmailAliasRestrictionEnabled: false,
              EmailGmailVerifierEnabled: false,
              EmailDomainWhitelist: '',
            }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )

    fireEvent.click(
      screen.getByRole('switch', { name: 'Verify Gmail Recipients' })
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(systemSettingsAPI.updateSystemOption).toHaveBeenCalledWith({
        key: 'EmailGmailVerifierEnabled',
        value: true,
      })
    )
  })
})
