import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import { Combobox } from '../combobox'
import { ComboboxInput } from '../combobox-input'

afterEach(cleanup)

test('legacy options wrapper searches and selects by keyboard without clearing on Escape', async () => {
  const user = userEvent.setup()
  const onChange = vi.fn()
  render(
    <label>
      Backend
      <Combobox
        options={[
          { value: 'fast-id', label: 'Fast Assistant' },
          { value: 'stable-id', label: 'Stable Assistant' },
        ]}
        value='fast-id'
        onValueChange={onChange}
      />
    </label>
  )
  const input = screen.getByRole('combobox', { name: 'Backend' })
  await user.click(input)
  expect(input).toHaveFocus()
  expect(
    screen.getByRole('option', { name: 'Fast Assistant' })
  ).toHaveAttribute('aria-selected', 'true')
  await user.type(input, 'stable-id')
  await user.keyboard('{ArrowDown}')
  expect(input).toHaveAttribute(
    'aria-activedescendant',
    screen.getByRole('option', { name: 'Stable Assistant' }).id
  )
  await user.keyboard('{Enter}')
  expect(onChange).toHaveBeenLastCalledWith('stable-id')
  expect(input).toHaveAttribute('aria-expanded', 'false')
  await user.keyboard('{ArrowDown}')
  await user.type(input, 'no match')
  expect(screen.getByRole('status')).toHaveTextContent('No option found.')
  await user.keyboard('{Escape}')
  expect(input).toHaveValue('Fast Assistant')
  expect(onChange).toHaveBeenCalledTimes(1)
})

function CustomName() {
  const [value, setValue] = useState('My Claude')
  return (
    <ComboboxInput
      aria-label='Provider name'
      options={[]}
      value={value}
      onValueChange={setValue}
      allowCustomValue
    />
  )
}

test('custom value consumers retain the complete provider name during typing and blur', () => {
  render(<CustomName />)
  const input = screen.getByRole('combobox', { name: 'Provider name' })
  fireEvent.focus(input)
  expect(input).toHaveValue('My Claude')
  fireEvent.change(input, { target: { value: 'My Claude 日本語' } })
  fireEvent.mouseDown(document.body)
  expect(input).toHaveValue('My Claude 日本語')
})

test('input attributes and disabled state reach the accessible search input', () => {
  render(
    <ComboboxInput
      aria-label='Backend'
      aria-invalid
      aria-describedby='backend-error'
      disabled
      options={[]}
      onValueChange={vi.fn()}
    />
  )
  const input = screen.getByRole('combobox', { name: 'Backend' })
  expect(input).toBeDisabled()
  expect(input).toHaveAttribute('aria-invalid', 'true')
  expect(input).toHaveAttribute('aria-describedby', 'backend-error')
  expect(input).toHaveAttribute('aria-expanded', 'false')
})
