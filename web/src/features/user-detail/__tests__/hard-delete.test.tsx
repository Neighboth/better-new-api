import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { UserDetail } from '../index'

const mocks = vi.hoisted(() => ({
  currentUser: null as unknown,
  delete: vi.fn(),
  navigate: vi.fn(),
  getUserDetail: vi.fn(),
}))

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => mocks.navigate,
  useParams: () => ({ id: '42' }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({ auth: { user: mocks.currentUser } }),
}))

vi.mock('@/lib/api', () => ({
  api: {
    delete: mocks.delete,
    get: vi.fn(),
    post: vi.fn(),
  },
}))

vi.mock('../api', () => ({
  getUserDetail: mocks.getUserDetail,
}))

vi.mock('../components/user-api-keys-card', () => ({
  UserApiKeysCard: () => <div>User API keys</div>,
}))

vi.mock('../components/user-usage-logs-card', () => ({
  UserUsageLogsCard: () => <div>User usage logs</div>,
}))

vi.mock('@/components/group-rate-limit-card', () => ({
  GroupRateLimitCard: () => <div>Rate limits</div>,
}))

vi.mock('@/features/users/components/user-governance-dialogs', () => ({
  UserGovernanceActionDialog: () => null,
}))

function archivedUserDetail() {
  return {
    success: true,
    data: {
      user: {
        id: 42,
        username: 'archived-user',
        display_name: 'Archived User',
        email: 'archived@example.test',
        role: 1,
        status: 0,
        group: 'default',
        quota: 0,
        used_quota: 0,
        request_count: 0,
        CreatedAt: '2026-12-18T00:00:00Z',
        DeletedAt: '2026-12-18T01:00:00Z',
      },
      last_known_ip: '203.0.113.42',
      recent_logs: [],
      recent_logs_total: 0,
      active_sessions: [],
      active_sessions_count: 0,
      two_fa_enabled: false,
      oauth_bindings: [],
      subscriptions: [],
      tickets_count: 0,
      fine_tuning_jobs: [],
      warnings: [],
      warnings_total: 0,
      rate_limit: null,
      server_time: 1_700_000_000,
    },
  }
}

function renderDetail() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <UserDetail />
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.clearAllMocks()
  mocks.currentUser = null
})

it('shows the permanent-delete confirmation and redirects after successful deletion', async () => {
  mocks.currentUser = {
    id: 7,
    role: 10,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  mocks.delete.mockResolvedValue({ data: { success: true } })
  const user = userEvent.setup()

  renderDetail()

  const deleteButton = await screen.findByRole('button', {
    name: 'Permanently delete',
  })
  await user.click(deleteButton)

  const dialog = await screen.findByRole('alertdialog')
  expect(
    within(dialog).getByText('Permanently delete deleted user?')
  ).toBeVisible()
  await user.click(
    within(dialog).getByRole('button', { name: 'Permanently delete' })
  )

  await waitFor(() => {
    expect(mocks.delete).toHaveBeenCalledWith('/api/user/42')
    expect(mocks.navigate).toHaveBeenCalledWith({
      to: '/users',
      replace: true,
    })
  })
})

it('hides permanent deletion when the operator lacks permission or target role hierarchy', async () => {
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  mocks.currentUser = {
    id: 7,
    role: 10,
    permissions: { admin_permissions: { user: { delete: false } } },
  }
  renderDetail()
  await screen.findAllByText('Archived User')
  expect(
    screen.queryByRole('button', { name: 'Permanently delete' })
  ).not.toBeInTheDocument()

  cleanup()
  vi.clearAllMocks()
  mocks.currentUser = {
    id: 8,
    role: 1,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  renderDetail()
  await screen.findAllByText('Archived User')
  expect(
    screen.queryByRole('button', { name: 'Permanently delete' })
  ).not.toBeInTheDocument()
})

it('offers mail for archived accounts with user write permission and strict role hierarchy', async () => {
  mocks.currentUser = {
    id: 7,
    role: 10,
    permissions: { admin_permissions: { user: { write: true } } },
  }
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  renderDetail()
  expect(await screen.findByRole('button', { name: 'Send mail' })).toBeVisible()
})

it('does not offer mail without write permission', async () => {
  mocks.currentUser = {
    id: 7,
    role: 10,
    permissions: { admin_permissions: { user: { write: false } } },
  }
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  renderDetail()
  await screen.findAllByText('Archived User')
  expect(
    screen.queryByRole('button', { name: 'Send mail' })
  ).not.toBeInTheDocument()
})

it.each([10, 100])(
  'does not offer mail to an equal or higher target role (%s)',
  async (role) => {
    mocks.currentUser = {
      id: 7,
      role: 10,
      permissions: { admin_permissions: { user: { write: true } } },
    }
    const detail = archivedUserDetail()
    detail.data.user.role = role
    mocks.getUserDetail.mockResolvedValue(detail)
    renderDetail()
    await screen.findAllByText('Archived User')
    expect(
      screen.queryByRole('button', { name: 'Send mail' })
    ).not.toBeInTheDocument()
  }
)

it('uses only the balance list divider above referral balance', async () => {
  mocks.getUserDetail.mockResolvedValue(archivedUserDetail())
  renderDetail()
  const label = await screen.findByText('Referral balance', { selector: 'dt' })
  const list = label.closest('dl')
  expect(list).toHaveClass('divide-y')
  expect(
    list?.querySelector('[data-slot="separator"], [role="separator"]')
  ).toBeNull()
})
