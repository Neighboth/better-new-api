import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { HeaderActions } from '../header-actions'

afterEach(cleanup)

it('keeps mobile actions compact while allowing larger desktop spacing', () => {
  render(
    <HeaderActions
      aria-label='Header actions'
      role='group'
      className='sm:gap-1.5'
    >
      <button type='button'>Notifications</button>
      <button type='button'>Theme</button>
      <button type='button'>Settings</button>
      <button type='button'>Profile</button>
    </HeaderActions>
  )
  expect(screen.getByRole('group', { name: 'Header actions' })).toHaveClass(
    'gap-0.5',
    'sm:gap-1.5'
  )
  expect(
    screen.getAllByRole('button').map((button) => button.textContent)
  ).toEqual(['Notifications', 'Theme', 'Settings', 'Profile'])
})
