import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import * as systemSettingsAPI from '../../api'
import { SettingsPageProvider } from '../../components/settings-page-context'
import { TicketSettingsSection } from '../ticket-settings-section'

vi.mock('../../api', () => ({
  updateSystemOption: vi.fn(),
  updateSystemOptionsBulk: vi.fn(),
}))

const actionContainers: HTMLDivElement[] = []

afterEach(() => {
  actionContainers.splice(0).forEach((container) => container.remove())
  vi.clearAllMocks()
})

test('saves exactly the three configured ticket creation limits', async () => {
  vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mockResolvedValue({
    success: true,
    message: 'saved',
  })

  const actionsContainer = document.createElement('div')
  document.body.append(actionsContainer)
  actionContainers.push(actionsContainer)
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={queryClient}>
      <SettingsPageProvider actionsContainer={actionsContainer}>
        <TicketSettingsSection
          defaultValues={{
            enabled: true,
            liveSupportEnabled: true,
            notifyAdminOnNewTicket: true,
            notifyUserOnReply: true,
            guestDailyCreateLimit: 10,
            authenticatedDailyCreateLimit: 20,
            createCooldownSeconds: 30,
          }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )

  expect(
    screen.getByRole('spinbutton', {
      name: 'Guest Daily Ticket Creation Limit (per IP)',
    })
  ).toHaveValue(10)
  expect(
    screen.getByRole('spinbutton', {
      name: 'Authenticated Daily Ticket Creation Limit',
    })
  ).toHaveValue(20)
  expect(
    screen.getByRole('spinbutton', {
      name: 'Shared Ticket Creation Cooldown (seconds)',
    })
  ).toHaveValue(30)
  expect(
    screen.queryByRole('spinbutton', {
      name: 'Max Concurrent Live Support per IP',
    })
  ).not.toBeInTheDocument()

  fireEvent.change(
    screen.getByRole('spinbutton', {
      name: 'Guest Daily Ticket Creation Limit (per IP)',
    }),
    { target: { value: '8' } }
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))

  await waitFor(() =>
    expect(systemSettingsAPI.updateSystemOptionsBulk).toHaveBeenCalled()
  )
  const savedOptions = vi.mocked(systemSettingsAPI.updateSystemOptionsBulk).mock
    .calls[0][0]
  expect(savedOptions).toMatchObject({
    'ticket_setting.guest_daily_create_limit': 8,
    'ticket_setting.authenticated_daily_create_limit': 20,
    'ticket_setting.create_cooldown_seconds': 30,
  })
  expect(savedOptions).not.toHaveProperty(
    'ticket_setting.live_support_max_concurrent_per_ip'
  )
  expect(savedOptions).not.toHaveProperty(
    'ticket_setting.live_support_daily_guest_limit'
  )

  view.unmount()
  queryClient.clear()
})
