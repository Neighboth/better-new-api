import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { BotProtectionSection } from '../bot-protection-section'

vi.mock('@/components/captcha-widget', () => ({
  preloadMTCaptchaScript: vi.fn(),
}))

vi.mock('@/features/auth/components/captcha-dialog', () => ({
  CaptchaDialog: () => null,
}))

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

describe('BotProtectionSection', () => {
  test('preserves redacted secrets when saving other bot protection settings', async () => {
    vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mockResolvedValue({
      success: true,
      message: 'saved',
    })

    const container = document.createElement('div')
    document.body.append(container)
    actionContainers.push(container)
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SettingsPageProvider actionsContainer={container}>
          <BotProtectionSection
            defaultValues={{
              CaptchaType: 'image',
              CaptchaProviderOrder:
                'turnstile,recaptcha,hcaptcha,mtcaptcha,altcha,image',
              TurnstileSiteKey: 'site-key',
              TurnstileSecretKey: '',
              RecaptchaSecretKey: '',
              HCaptchaSecretKey: '',
              MTCaptchaPrivateKey: '',
              AltchaHMACKey: '',
            }}
            captchaFallbackEnabled={false}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )

    fireEvent.click(await screen.findByRole('button', { name: 'Save Changes' }))

    await waitFor(() =>
      expect(systemSettingsAPI.updateSystemOptionsBulk).toHaveBeenCalled()
    )
    const submittedOptions = vi.mocked(
      systemSettingsAPI.updateSystemOptionsBulk
    ).mock.calls[0][0]
    expect(submittedOptions).toMatchObject({ TurnstileSiteKey: 'site-key' })
    for (const key of [
      'TurnstileSecretKey',
      'RecaptchaSecretKey',
      'HCaptchaSecretKey',
      'MTCaptchaPrivateKey',
      'AltchaHMACKey',
    ]) {
      expect(submittedOptions).not.toHaveProperty(key)
    }

    view.unmount()
    queryClient.clear()
  })

  test('renders captcha fallback order as plain rows without nested bordered boxes', async () => {
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={queryClient}>
        <BotProtectionSection
          defaultValues={{
            CaptchaType: 'image',
            CaptchaProviderOrder:
              'turnstile,recaptcha,hcaptcha,mtcaptcha,altcha,image',
          }}
          captchaFallbackEnabled
        />
      </QueryClientProvider>
    )

    const order = await screen.findByRole('list', {
      name: 'Captcha fallback order',
    })
    expect(order.className).not.toMatch(/border/)
    const rows = within(order).getAllByRole('listitem')
    expect(rows).toHaveLength(6)
    for (const row of rows) {
      expect(row.className).not.toMatch(/border/)
    }
    expect(rows[0]).toHaveTextContent('Cloudflare Turnstile')
    expect(rows[0]).toHaveTextContent('First tried (default)')
    expect(
      within(order).getByRole('button', {
        name: 'Move Cloudflare Turnstile down',
      })
    ).toBeEnabled()

    view.unmount()
    queryClient.clear()
  })

  test('disables the save action while its bulk settings request is pending', async () => {
    let finishSave: (() => void) | undefined
    vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mockImplementation(
      () =>
        new Promise((resolve) => {
          finishSave = () => resolve({ success: true, message: 'saved' })
        })
    )

    const container = document.createElement('div')
    document.body.append(container)
    actionContainers.push(container)
    const queryClient = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SettingsPageProvider actionsContainer={container}>
          <BotProtectionSection
            defaultValues={{
              CaptchaType: 'image',
              CaptchaProviderOrder:
                'turnstile,recaptcha,hcaptcha,mtcaptcha,altcha,image',
            }}
            captchaFallbackEnabled={false}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )

    const saveButton = await screen.findByRole('button', {
      name: 'Save Changes',
    })
    fireEvent.click(saveButton)

    await waitFor(() => expect(saveButton).toBeDisabled())
    finishSave?.()
    await waitFor(() => expect(saveButton).toBeEnabled())

    view.unmount()
    queryClient.clear()
  })
})
