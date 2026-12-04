import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, test, vi } from 'vitest'

import { MultiKeyTestDialog } from '../multi-key-test-dialog'

const selectedChannel = { id: 42, name: 'Multi-key test channel' }

vi.mock('../../../api', () => ({
  deleteMultiKeys: vi.fn(),
  testAllKeysOfChannel: vi.fn().mockResolvedValue({
    success: true,
    data: [
      {
        index: 0,
        key: 'key-a',
        status: 'error',
        latency_ms: 0,
        error: 'Upstream rejected this key',
      },
    ],
  }),
}))

vi.mock('../../channels-provider', () => ({
  useChannels: () => ({
    currentRow: selectedChannel,
  }),
}))

describe('multi-key test results', () => {
  test('shows per-key upstream errors after testing a channel', async () => {
    const queryClient = new QueryClient()
    const view = render(
      <QueryClientProvider client={queryClient}>
        <MultiKeyTestDialog open onOpenChange={() => undefined} />
      </QueryClientProvider>
    )

    expect(await screen.findByText('Upstream rejected this key')).toBeVisible()

    view.unmount()
    queryClient.clear()
  })
})
