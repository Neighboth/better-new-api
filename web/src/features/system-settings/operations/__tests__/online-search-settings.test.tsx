import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { OnlineSearchSettingsSection } from '../online-search-settings-section'

const save = vi.hoisted(() => vi.fn())
vi.mock('../../hooks/use-update-option', () => ({
  useUpdateOptionsBulk: () => ({ mutateAsync: save, isPending: false }),
}))

beforeEach(() => {
  save.mockReset()
})

it('saves the selected engine and surface flags together and preserves the SearXNG URL when switching', async () => {
  const user = userEvent.setup()
  const portal = document.createElement('div')
  document.body.append(portal)
  try {
    render(
      <SettingsPageProvider actionsContainer={portal}>
        <OnlineSearchSettingsSection
          defaultValues={{
            searxngUrl: 'https://search.example',
            liveEnabled: true,
            studioEnabled: true,
          }}
        />
      </SettingsPageProvider>
    )
    const engine = screen.getByRole('combobox', { name: 'Web search engine' })
    expect(engine).toHaveValue('searxng')
    expect(screen.getByRole('button', { name: 'Save Changes' })).toBeDisabled()
    await user.selectOptions(engine, 'wikipedia')
    expect(screen.queryByLabelText('SearXNG URL')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith(
        expect.objectContaining({
          'online_search_setting.engine': 'wikipedia',
          'online_search_setting.searxng_url': 'https://search.example',
          'playground_setting.web_search_live_enabled': 'true',
          'playground_setting.web_search_studio_enabled': 'true',
        })
      )
    )
    await user.selectOptions(engine, 'searxng')
    expect(screen.getByLabelText('SearXNG URL')).toHaveValue(
      'https://search.example'
    )
    await user.selectOptions(engine, 'disabled')
    await user.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() =>
      expect(save).toHaveBeenLastCalledWith(
        expect.objectContaining({ 'online_search_setting.engine': 'disabled' })
      )
    )
  } finally {
    portal.remove()
  }
})
