import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ModelTagsSection } from '../model-tags-section'

vi.mock('@/lib/api', () => ({ api: { put: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('switching languages before adding a suffix preserves each draft and refreshes the dashboard only after a successful save', async () => {
  vi.mocked(api.put)
    .mockResolvedValueOnce({ data: { success: false } })
    .mockResolvedValueOnce({ data: { success: true } })
  const client = new QueryClient()
  client.setQueryData(['status'], { model_tags_config: '' })
  const actions = document.createElement('div')
  document.body.append(actions)
  try {
    render(
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actions}>
          <ModelTagsSection enabled config='' />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.type(screen.getByPlaceholderText(':custom-tag'), 'fast')
    await user.click(screen.getByRole('button', { name: 'Türkçe' }))
    const description = screen.getByPlaceholderText(
      /Describe what this model tag does/
    )
    await user.type(description, 'Hızlı')
    await user.click(screen.getByRole('button', { name: 'English' }))
    expect(
      screen.getByRole('button', { name: 'English', pressed: true })
    ).toHaveFocus()
    expect(description).toHaveValue('')
    await user.type(description, 'Fast')
    await user.click(screen.getByRole('button', { name: 'Français' }))
    await user.click(screen.getByRole('button', { name: 'Add tag' }))
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
    expect(client.getQueryState(['status'])?.isInvalidated).toBe(false)
    await user.click(screen.getByRole('button', { name: 'Türkçe' }))
    expect(screen.getByDisplayValue('Hızlı')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(client.getQueryState(['status'])?.isInvalidated).toBe(true)
    )
    const payload = vi.mocked(api.put).mock.calls[1][1] as {
      options: Record<string, string>
    }
    expect(
      JSON.parse(payload.options['console_setting.model_tags_config'])
        .custom_tags
    ).toMatchObject([
      {
        tag: ':fast',
        description: 'Fast',
        descriptions_i18n: { tr: 'Hızlı', en: 'Fast' },
      },
    ])
  } finally {
    client.clear()
    actions.remove()
  }
})
