import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import * as usersApi from '../../api'
import { UserQuotaDialog } from '../user-quota-dialog'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderDialog() {
  const onSuccess = vi.fn()
  const adjust = vi
    .spyOn(usersApi, 'adjustUserQuota')
    .mockResolvedValue({ success: true, message: '' })
  render(
    <UserQuotaDialog
      open
      onOpenChange={vi.fn()}
      userId={7}
      currentQuota={500000}
      currentTokens={1200}
      currentRequests={5}
      onSuccess={onSuccess}
    />
  )
  return { adjust, onSuccess }
}

it('adds token balance as a whole token count and sends the tokens balance type', async () => {
  const { adjust, onSuccess } = renderDialog()
  const user = userEvent.setup()

  await user.click(screen.getByRole('button', { name: 'Tokens' }))
  expect(screen.getByText(/Current balance: 1[.,]200/)).toBeVisible()
  await user.type(screen.getByPlaceholderText('Enter token count'), '300')
  await user.click(screen.getByRole('button', { name: 'Confirm' }))

  await waitFor(() =>
    expect(adjust).toHaveBeenCalledWith({
      id: 7,
      action: 'add_quota',
      mode: 'add',
      value: 300,
      balance_type: 'tokens',
    })
  )
  expect(onSuccess).toHaveBeenCalled()
})

it('keeps a space on both sides of the sign in the add preview', async () => {
  renderDialog()
  const user = userEvent.setup()

  await user.click(screen.getByRole('button', { name: 'Tokens' }))
  await user.type(screen.getByPlaceholderText('Enter token count'), '300')

  expect(
    screen.getByText(/Current balance: 1[.,]200 \+ 300 = 1[.,]500/)
  ).toBeVisible()
})

it('overrides request balance and sends the requests balance type', async () => {
  const { adjust } = renderDialog()
  const user = userEvent.setup()

  await user.click(screen.getByRole('button', { name: 'Requests' }))
  await user.click(screen.getByRole('button', { name: 'Override' }))
  expect(screen.getByText(/Current balance: 5 →/)).toBeVisible()
  await user.type(screen.getByPlaceholderText('Enter request count'), '25')
  await user.click(screen.getByRole('button', { name: 'Confirm' }))

  await waitFor(() =>
    expect(adjust).toHaveBeenCalledWith({
      id: 7,
      action: 'add_quota',
      mode: 'override',
      value: 25,
      balance_type: 'requests',
    })
  )
})
