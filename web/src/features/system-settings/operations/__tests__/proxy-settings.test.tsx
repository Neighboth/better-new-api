import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ProxySettingsSection } from '../proxy-settings-section'

const save = vi.hoisted(() => vi.fn())
vi.mock('../../hooks/use-update-option', () => ({
  useUpdateOptionsBulk: () => ({ mutateAsync: save, isPending: false }),
}))

it('defaults to hourly checks and prevents invalid intervals in the portal save action', async () => {
  const user = userEvent.setup()
  const portal = document.createElement('div')
  document.body.append(portal)
  try {
    render(
      <SettingsPageProvider actionsContainer={portal}>
        <ProxySettingsSection />
      </SettingsPageProvider>
    )
    const interval = screen.getByRole('spinbutton', {
      name: 'Health check interval (minutes)',
    })
    const button = screen.getByRole('button', { name: 'Save Changes' })
    expect(interval).toHaveValue(60)
    await user.clear(interval)
    expect(button).toBeDisabled()
    await user.type(interval, '1441')
    expect(button).toBeDisabled()
    await user.clear(interval)
    await user.type(interval, '30')
    await user.click(button)
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({ ProxyAutoTestIntervalMinutes: '30' })
    )
  } finally {
    portal.remove()
  }
})
