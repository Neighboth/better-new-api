import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, describe, expect, it } from 'vitest'

import type { CombinedModelRow } from '../../types'
import { CombinedModelEditor } from '../combined-model-editor'

afterEach(cleanup)

function Editor(props: {
  initial?: CombinedModelRow[]
  disabled?: boolean
  invalid?: boolean
}) {
  const [value, onChange] = useState<CombinedModelRow[]>(() =>
    (props.initial ?? []).map((row) => ({
      ...row,
      editor_id: crypto.randomUUID(),
      variants: row.variants.map((variant) => ({
        ...variant,
        editor_id: crypto.randomUUID(),
      })),
    }))
  )
  return (
    <CombinedModelEditor
      value={value}
      onChange={onChange}
      disabled={props.disabled}
      invalid={props.invalid}
      modelOptions={['flash', 'stable']}
    />
  )
}

describe('combined model editor', () => {
  it('creates and edits aliases, context limits and separate variant visibility using labeled controls', async () => {
    const user = userEvent.setup()
    render(<Editor />)
    expect(
      screen.getByText('No combined models configured.')
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Add combined model' }))
    await user.type(
      screen.getByRole('textbox', { name: 'Combined model ID' }),
      'deepseek-combined'
    )
    await user.type(
      screen.getByRole('combobox', { name: 'Variant 1 model ID' }),
      'flash'
    )
    const limit = screen.getByRole('spinbutton', {
      name: 'Variant 1 context limit',
    })
    await user.clear(limit)
    await user.type(limit, '64000')
    expect(limit).toHaveValue(64000)
    const visibility = screen.getByRole('switch', {
      name: 'Also publish variants as separate models',
    })
    visibility.focus()
    await user.keyboard(' ')
    expect(visibility).toBeChecked()
    await user.click(screen.getByRole('button', { name: 'Add variant' }))
    await user.type(
      screen.getByRole('combobox', { name: 'Variant 2 model ID' }),
      'stable'
    )
    expect(
      screen.getByRole('combobox', { name: 'Variant 1 model ID' })
    ).toHaveValue('flash')
    expect(
      screen.getByRole('spinbutton', { name: 'Variant 2 context limit' })
    ).toHaveValue(0)
  })

  it('reorders complete variants by keyboard without losing limits and permits removing variants and aliases', async () => {
    const user = userEvent.setup()
    render(
      <Editor
        initial={[
          {
            alias: 'combined',
            variants: [
              { model: 'flash', max_context_tokens: 64000 },
              { model: 'stable', max_context_tokens: 128000 },
            ],
          },
        ]}
      />
    )
    expect(
      screen.getByRole('button', { name: 'Move variant 1 up' })
    ).toBeDisabled()
    expect(
      screen.getByRole('button', { name: 'Move variant 2 down' })
    ).toBeDisabled()
    screen.getByRole('button', { name: 'Move variant 2 up' }).focus()
    await user.keyboard('{Enter}')
    expect(
      screen.getByRole('combobox', { name: 'Variant 1 model ID' })
    ).toHaveValue('stable')
    expect(
      screen.getByRole('spinbutton', { name: 'Variant 1 context limit' })
    ).toHaveValue(128000)
    expect(
      screen.getByRole('combobox', { name: 'Variant 1 model ID' })
    ).toHaveFocus()
    await user.click(screen.getByRole('button', { name: 'Remove variant 1' }))
    expect(
      screen.getByRole('combobox', { name: 'Variant 1 model ID' })
    ).toHaveValue('flash')
    expect(
      screen.getByRole('spinbutton', { name: 'Variant 1 context limit' })
    ).toHaveValue(64000)
    await user.click(
      screen.getByRole('button', { name: 'Remove combined model 1' })
    )
    expect(
      screen.getByText('No combined models configured.')
    ).toBeInTheDocument()
  })

  it('locks all editing when permission is absent or saving and exposes invalid field state', async () => {
    const user = userEvent.setup()
    render(
      <Editor
        disabled
        invalid
        initial={[{ alias: 'combined', variants: [{ model: 'flash' }] }]}
      />
    )
    expect(
      screen.getByRole('textbox', { name: 'Combined model ID' })
    ).toBeDisabled()
    expect(
      screen.getByRole('textbox', { name: 'Combined model ID' })
    ).toHaveAttribute('aria-invalid', 'true')
    const visibility = screen.getByRole('switch', {
      name: 'Also publish variants as separate models',
    })
    expect(visibility).toHaveAttribute('aria-disabled', 'true')
    await user.click(visibility)
    await user.click(screen.getByRole('button', { name: 'Add variant' }))
    expect(visibility).not.toBeChecked()
    expect(screen.getAllByRole('combobox')).toHaveLength(1)
  })

  it('prevents adding variants past the supported maximum', () => {
    render(
      <Editor
        initial={[
          {
            alias: 'combined',
            variants: Array.from({ length: 16 }, (_, i) => ({
              model: `variant-${i}`,
            })),
          },
        ]}
      />
    )
    expect(screen.getByRole('button', { name: 'Add variant' })).toBeDisabled()
  })
})
