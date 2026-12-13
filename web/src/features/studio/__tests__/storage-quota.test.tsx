import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { VideoStorageQuota } from '../index'

afterEach(cleanup)

it('asks the user to free space when storage is full instead of promising browser-only storage', () => {
  const client = new QueryClient()
  client.setQueryData(['media-storage'], { used_bytes: 100, limit_bytes: 100 })
  render(
    <QueryClientProvider client={client}>
      <VideoStorageQuota deleting={false} onConfirmOldest={vi.fn()} />
    </QueryClientProvider>
  )
  expect(
    screen.getByText(
      'Video storage quota is full; free space in Storage before generating another video.'
    )
  ).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Delete oldest' })).toBeEnabled()
  expect(screen.queryByText(/IndexedDB/)).not.toBeInTheDocument()
})
