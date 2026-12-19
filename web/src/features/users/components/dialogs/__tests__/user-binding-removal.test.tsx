import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { UserBindingDialog } from '../user-binding-dialog'

const originalGetAnimations = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'getAnimations'
)

beforeEach(() => {
  Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  if (originalGetAnimations) {
    Object.defineProperty(
      HTMLElement.prototype,
      'getAnimations',
      originalGetAnimations
    )
  } else {
    Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
  }
})

test('admin removal sends the Discord binding type rather than its database field name', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/status') {
      return { data: { success: true, data: { discord_oauth: false } } }
    }
    if (String(url).endsWith('/oauth/bindings')) {
      return { data: { success: true, data: [] } }
    }
    return {
      data: {
        success: true,
        data: { id: 42, username: 'alice', discord_id: 'd-123' },
      },
    }
  })
  const remove = vi
    .spyOn(api, 'delete')
    .mockResolvedValue({ data: { success: true } })
  const onUnbindSuccess = vi.fn()
  render(
    <UserBindingDialog
      open
      onOpenChange={vi.fn()}
      userId={42}
      onUnbindSuccess={onUnbindSuccess}
    />
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Unbind Discord' }))
  fireEvent.click(screen.getByRole('button', { name: 'Confirm Unbind' }))
  await waitFor(() =>
    expect(remove).toHaveBeenCalledWith('/api/user/42/bindings/discord')
  )
  await waitFor(() => expect(onUnbindSuccess).toHaveBeenCalledOnce())
  expect(get).toHaveBeenCalledWith('/api/user/42')
})
