import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test } from 'vitest'

import { RiskEvidenceDialog } from '../risk-evidence'

afterEach(cleanup)

test('opening reasons displays the actual event ID and recorded observations as text', async () => {
  const user = userEvent.setup()
  render(
    <RiskEvidenceDialog
      evidence={[
        { label: 'Event ID', value: '#42' },
        { label: 'request_hash', value: 'abc123' },
        { label: 'count', value: '20' },
        { label: 'Details', value: '<script>unsafe()</script>' },
      ]}
    />
  )
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Reasons and evidence' }))
  expect(screen.getByRole('dialog')).toHaveTextContent('#42')
  expect(screen.getByRole('dialog')).toHaveTextContent('abc123')
  expect(screen.getByText('<script>unsafe()</script>')).toBeVisible()
  expect(screen.getByRole('dialog').querySelector('script')).toBeNull()
})
