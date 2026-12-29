import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'

import { UsersProvider } from '../components/users-provider'
import { UsersTable } from '../components/users-table'
import { usersSearchSchema } from '../lib/user-search'

const apiMocks = vi.hoisted(() => ({
  getUsers: vi.fn(),
  searchUsers: vi.fn(),
}))

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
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

const pageResponse = {
  success: true,
  data: {
    items: [
      {
        id: 3,
        username: 'suspended-user',
        display_name: 'Suspended User',
        email: 'suspended@example.test',
        quota: 0,
        used_quota: 0,
        request_count: 0,
        group: 'default',
        status: 3,
        role: 1,
      },
    ],
    total: 45,
    page: 1,
    page_size: 20,
  },
}

function UsersTestPage() {
  return (
    <UsersProvider>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Content>
          <UsersTable />
        </SectionPageLayout.Content>
      </SectionPageLayout>
    </UsersProvider>
  )
}

async function renderUsersPage(initialUrl: string) {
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
    history: createMemoryHistory({ initialEntries: [initialUrl] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return router
}

afterEach(() => {
  vi.clearAllMocks()
})

test('moving to the next page keeps the suspended status filter active', async () => {
  apiMocks.searchUsers.mockResolvedValue(pageResponse)
  const router = await renderUsersPage('/users?status=%5B%223%22%5D')

  await waitFor(() =>
    expect(apiMocks.searchUsers).toHaveBeenCalledWith(
      expect.objectContaining({ p: 1, status: '3' })
    )
  )
  expect(apiMocks.getUsers).not.toHaveBeenCalled()
  await screen.findByText('suspended-user')
  const nextButton = screen.getByRole('button', { name: 'Go to next page' })
  await waitFor(() => expect(nextButton).toBeEnabled())

  fireEvent.click(nextButton)

  await waitFor(() =>
    expect(apiMocks.searchUsers).toHaveBeenCalledWith(
      expect.objectContaining({ p: 2, status: '3' })
    )
  )
  expect(apiMocks.getUsers).not.toHaveBeenCalled()
  expect(router.state.location.search).toMatchObject({ status: ['3'], page: 2 })
})

test('reloading the users URL restores the status filter and the page', async () => {
  apiMocks.searchUsers.mockResolvedValue(pageResponse)
  await renderUsersPage('/users?status=%5B%223%22%5D&page=2')

  await waitFor(() =>
    expect(apiMocks.searchUsers).toHaveBeenCalledWith(
      expect.objectContaining({ p: 2, status: '3' })
    )
  )
  expect(apiMocks.getUsers).not.toHaveBeenCalled()
})
