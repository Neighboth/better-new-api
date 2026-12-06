import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { getAllModels } from '@/features/channels/api'
import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { SensitiveWordsSection } from '../sensitive-words-section'

vi.mock('@/features/channels/api', () => ({
  getAllModels: vi.fn(),
}))

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

describe('SensitiveWordsSection', () => {
  it('scans prompts without a separate timing switch and hides inactive settings', async () => {
    vi.mocked(getAllModels).mockResolvedValue({
      success: true,
      data: [{ id: 'moderation-model-id', display_name: 'Moderation Model' }],
    })
    vi.mocked(api.get).mockResolvedValue({ data: { data: ['staff'] } })

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const user = userEvent.setup()
    const view = render(
      <QueryClientProvider client={queryClient}>
        <SettingsPageProvider actionsContainer={null}>
          <SensitiveWordsSection
            defaultValues={{
              CheckSensitiveEnabled: false,
              SensitiveWords: '',
              ModerationEnabled: false,
              ModerationModels: '',
              ModerationExemptModels: '[]',
              ModerationExemptGroups: '[]',
              ModerationExemptUsers: '[]',
            }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )

    expect(
      screen.queryByRole('switch', { name: 'Inspect user prompts' })
    ).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Blocked keywords')).not.toBeInTheDocument()
    expect(
      screen.queryByPlaceholderText(
        'Select moderation models in priority order...'
      )
    ).not.toBeInTheDocument()

    await user.click(
      screen.getByRole('switch', { name: 'Sensitive keyword filter' })
    )
    expect(screen.getByLabelText('Blocked keywords')).toBeVisible()

    await user.click(
      screen.getByRole('switch', { name: 'Model-based moderation' })
    )
    const modelSelector = await screen.findByPlaceholderText(
      'Select moderation models in priority order...'
    )
    await user.click(modelSelector)
    expect(
      await screen.findByRole('option', { name: 'Moderation Model' })
    ).toBeVisible()

    await user.keyboard('{Escape}')
    await user.click(
      screen.getByRole('switch', { name: 'Sensitive keyword filter' })
    )
    await user.click(
      screen.getByRole('switch', { name: 'Model-based moderation' })
    )
    expect(screen.queryByLabelText('Blocked keywords')).not.toBeInTheDocument()
    expect(
      screen.queryByPlaceholderText(
        'Select moderation models in priority order...'
      )
    ).not.toBeInTheDocument()

    view.unmount()
    queryClient.clear()
  })
})
