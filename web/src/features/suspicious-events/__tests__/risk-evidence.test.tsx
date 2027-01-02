import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { BehavioralRiskCards, RiskEvidenceDialog } from '../risk-evidence'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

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

test('behavioral events use compact rows and readable recorded evidence', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            id: 43,
            username: 'alice',
            event_type: 'repeated_model_request',
            created_at: 1700000000,
            details: '',
            details_data: JSON.stringify({
              key: 'repeated_model_request',
              args: {
                model: 'model-one',
                request_sha256: 'abc123',
                count: 20,
                observed_at: [1700000000, 1700000010],
                window_seconds: 600,
              },
            }),
          },
        ],
      },
    },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <BehavioralRiskCards search='' />
    </QueryClientProvider>
  )
  expect(
    await screen.findByRole('row', {
      name: /alice.*Repeated identical model requests/,
    })
  ).toBeVisible()
  await userEvent
    .setup()
    .click(screen.getByRole('button', { name: 'Reasons and evidence' }))
  const dialog = screen.getByRole('dialog')
  expect(dialog).toHaveTextContent('Request fingerprint (SHA-256)')
  expect(dialog).toHaveTextContent('abc123')
  expect(dialog).toHaveTextContent('Repeated request count')
  expect(dialog).toHaveTextContent('20')
  expect(dialog).not.toHaveTextContent('request_sha256')
  expect(dialog).not.toHaveTextContent('repeated_model_request')
  client.clear()
})
