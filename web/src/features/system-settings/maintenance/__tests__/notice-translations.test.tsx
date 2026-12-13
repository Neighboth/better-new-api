import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { NoticeSection } from '../notice-section'

vi.mock('@/lib/api', () => ({ api: { put: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

test('saving a notice translation preserves the original and other locales and refreshes notifications', async () => {
  vi.mocked(api.put)
    .mockResolvedValueOnce({ data: { success: false } })
    .mockResolvedValueOnce({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  client.setQueryData(['notice'], { success: true, data: 'Original notice' })
  const actions = document.createElement('div')
  document.body.append(actions)
  try {
    render(
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actions}>
          <NoticeSection
            defaultValue='Original notice'
            defaultTranslations='{"fr":{"content":"Avis français"}}'
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Editing language' }),
      'tr'
    )
    await user.type(
      screen.getByRole('textbox', {
        name: 'Announcement content (Translation)',
      }),
      'Türkçe bildirim'
    )
    await user.click(screen.getByRole('button', { name: 'Save notice' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Failed to update setting'
    )
    expect(client.getQueryState(['notice'])?.isInvalidated).toBe(false)
    expect(screen.getByDisplayValue('Türkçe bildirim')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Save notice' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/bulk', {
        options: {
          Notice: 'Original notice',
          NoticeTranslations:
            '{"fr":{"content":"Avis français"},"tr":{"content":"Türkçe bildirim"}}',
        },
      })
    )
    await waitFor(() =>
      expect(client.getQueryState(['notice'])?.isInvalidated).toBe(true)
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  } finally {
    client.clear()
    actions.remove()
  }
})
