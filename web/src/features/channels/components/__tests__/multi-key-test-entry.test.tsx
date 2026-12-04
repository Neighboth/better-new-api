import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Row } from '@tanstack/react-table'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, test } from 'vitest'

import { channelSchema, type Channel } from '../../types'
import { ChannelsProvider, useChannels } from '../channels-provider'
import { DataTableRowActions } from '../data-table-row-actions'

const channel = channelSchema.parse({
  id: 42,
  type: 1,
  key: 'key-a,key-b',
  status: 1,
  name: 'Multi-key test channel',
  created_time: 0,
  test_time: 0,
  response_time: 0,
  balance_updated_time: 0,
  channel_info: {
    is_multi_key: true,
    multi_key_size: 2,
    multi_key_polling_index: 0,
    multi_key_mode: 'random',
  },
})

function ChannelActionHarness() {
  const context = useChannels()

  return (
    <>
      <DataTableRowActions
        row={{ original: channel } as unknown as Row<Channel>}
      />
      <output aria-label='Selected channel action'>
        {context.open ?? 'closed'}:{context.currentRow?.name ?? ''}
      </output>
    </>
  )
}

describe('multi-key test entry point', () => {
  test('opens detailed key errors for the selected multi-key channel', async () => {
    const queryClient = new QueryClient()
    render(
      <QueryClientProvider client={queryClient}>
        <ChannelsProvider>
          <ChannelActionHarness />
        </ChannelsProvider>
      </QueryClientProvider>
    )

    fireEvent.click(screen.getByRole('button', { name: 'Open menu' }))
    fireEvent.click(
      await screen.findByRole('menuitem', { name: 'Test Key Errors' })
    )

    expect(screen.getByLabelText('Selected channel action')).toHaveTextContent(
      'multi-key-test:Multi-key test channel'
    )
    queryClient.clear()
  })
})
