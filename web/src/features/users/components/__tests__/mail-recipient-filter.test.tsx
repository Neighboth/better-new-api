import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'

import { USER_STATUS, isUserMailEligible } from '../../constants'
import type { User } from '../../types'
import { usersSearchSchema } from '../../lib/user-search'
import { UsersProvider, useUsers } from '../users-provider'
import { UsersTable } from '../users-table'

const apiMocks = vi.hoisted(() => ({
  getUsers: vi.fn(),
  searchUsers: vi.fn(),
}))

vi.mock('../../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../api')>()
  return {
    ...actual,
    getUsers: apiMocks.getUsers,
    searchUsers: apiMocks.searchUsers,
  }
})

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({
      auth: {
        user: {
          id: 1,
          role: 100,
          admin_permissions: {
            user: { read: true, write: true, delete: true },
          },
        },
      },
    }),
}))

function makeUser(id: number, status: number, deleted = false): User {
  return {
    id,
    username: `user-${id}`,
    display_name: `User ${id}`,
    email: `user-${id}@example.test`,
    quota: 0,
    used_quota: 0,
    request_count: 0,
    group: 'default',
    status,
    role: 1,
    DeletedAt: deleted ? '2026-12-18T00:00:00Z' : null,
  }
}

function MailProbe() {
  const { mailOpen, mailUserIds } = useUsers()
  return (
    <div data-testid='mail-probe'>
      {mailOpen ? 'open' : 'closed'}:{mailUserIds.join(',')}
    </div>
  )
}

function UsersTestPage() {
  return (
    <UsersProvider>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Content>
          <UsersTable />
          <MailProbe />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    </UsersProvider>
  )
}

async function renderUsersTable(users: User[]) {
  apiMocks.getUsers.mockResolvedValue({
    success: true,
    data: { items: users, total: users.length, page: 1, page_size: 20 },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const rootRoute = createRootRoute()
  const authenticatedRoute = createRoute({
    getParentRoute: () => rootRoute,
    id: '_authenticated',
  })
  const usersRoute = createRoute({
    getParentRoute: () => authenticatedRoute,
    path: '/users/',
    validateSearch: usersSearchSchema,
    component: UsersTestPage,
  })
  const router = createRouter({
    routeTree: rootRoute.addChildren([
      authenticatedRoute.addChildren([usersRoute]),
    ]),
    history: createMemoryHistory({ initialEntries: ['/users'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.clearAllMocks()
})

test('only enabled non-deleted accounts are mail eligible', () => {
  expect(isUserMailEligible(makeUser(1, USER_STATUS.ENABLED))).toBe(true)
  expect(isUserMailEligible(makeUser(2, USER_STATUS.DISABLED))).toBe(false)
  expect(isUserMailEligible(makeUser(3, USER_STATUS.SUSPENDED))).toBe(false)
  expect(isUserMailEligible(makeUser(4, USER_STATUS.BANNED))).toBe(false)
  expect(
    isUserMailEligible(makeUser(5, USER_STATUS.ENABLED, true))
  ).toBe(false)
})

test('selecting all rows in the users table sends only eligible accounts to the mail dialog', async () => {
  const users = [
    makeUser(1, USER_STATUS.ENABLED),
    makeUser(2, USER_STATUS.DISABLED),
    makeUser(3, USER_STATUS.SUSPENDED),
    makeUser(4, USER_STATUS.BANNED),
    makeUser(5, USER_STATUS.ENABLED, true),
    makeUser(6, USER_STATUS.ENABLED),
  ]
  await renderUsersTable(users)

  await screen.findByText('user-1')
  for (const username of ['user-2', 'user-3', 'user-4', 'user-5']) {
    const row = screen.getByText(username).closest('tr')
    expect(row).not.toBeNull()
    const checkbox = within(row as HTMLElement).getByRole('checkbox', {
      name: 'Select row',
    })
    expect(checkbox).toHaveAttribute('aria-disabled', 'true')
  }

  fireEvent.click(screen.getByRole('checkbox', { name: 'Select all' }))
  const sendMail = await screen.findByRole('button', { name: 'Send mail' })
  fireEvent.click(sendMail)

  await waitFor(() =>
    expect(screen.getByTestId('mail-probe')).toHaveTextContent('open:1,6')
  )
})
