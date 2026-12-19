import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import type { User } from '../../types'
import { DataTableRowActions } from '../data-table-row-actions'

const mocks = vi.hoisted(() => ({
  currentUser: null as unknown,
  setCurrentRow: vi.fn(),
  setOpen: vi.fn(),
  navigate: vi.fn(),
}))

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => mocks.navigate,
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (state: unknown) => unknown) =>
    selector({ auth: { user: mocks.currentUser } }),
}))

vi.mock('../users-provider', () => ({
  useUsers: () => ({
    setOpen: mocks.setOpen,
    setCurrentRow: mocks.setCurrentRow,
    triggerRefresh: vi.fn(),
  }),
}))

function makeUser(user: Partial<User> = {}): User {
  return {
    id: 42,
    username: 'archived-user',
    role: 1,
    status: -1,
    DeletedAt: '2026-12-18T00:00:00Z',
    ...user,
  } as User
}

function makeRow(user: Partial<User> = {}) {
  return { original: makeUser(user) } as never
}

afterEach(() => {
  cleanup()
  mocks.setCurrentRow.mockReset()
  mocks.setOpen.mockReset()
  mocks.navigate.mockReset()
  mocks.currentUser = {
    role: 10,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
})

it('shows details and an authorized permanent-delete action for archived users', async () => {
  mocks.currentUser = {
    role: 10,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
  const user = makeUser({ username: 'archived-user' })
  const userActor = userEvent.setup()
  render(<DataTableRowActions row={makeRow(user)} />)

  await userActor.click(screen.getByRole('button', { name: 'User details' }))
  expect(mocks.navigate).toHaveBeenCalledWith({
    to: '/users/$id',
    params: { id: '42' },
  })

  await userActor.click(
    screen.getByRole('button', { name: 'Permanently delete' })
  )
  expect(mocks.setCurrentRow).toHaveBeenCalledWith(user)
  expect(mocks.setOpen).toHaveBeenCalledWith('delete')
})

it('hides permanent deletion when the operator lacks delete permission or target is root', () => {
  mocks.currentUser = {
    role: 10,
    permissions: { admin_permissions: { user: { delete: false } } },
  }
  const view = render(<DataTableRowActions row={makeRow({})} />)
  expect(
    screen.queryByRole('button', { name: 'Permanently delete' })
  ).toBeNull()

  mocks.currentUser = {
    role: 100,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
  view.rerender(<DataTableRowActions row={makeRow({ role: 100 })} />)
  expect(
    screen.queryByRole('button', { name: 'Permanently delete' })
  ).toBeNull()

  mocks.currentUser = {
    role: 10,
    permissions: { admin_permissions: { user: { delete: true } } },
  }
  view.rerender(<DataTableRowActions row={makeRow({ role: 10 })} />)
  expect(
    screen.queryByRole('button', { name: 'Permanently delete' })
  ).toBeNull()
})
