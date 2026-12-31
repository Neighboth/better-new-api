import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import {
  AxiosHeaders,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios'
import { useEffect } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'

import { testChannel } from '../../../api'
import { channelSchema } from '../../../types'
import { ChannelsProvider, useChannels } from '../../channels-provider'
import { ChannelTestDialog } from '../channel-test-dialog'

const originalAdapter = api.defaults.adapter
const pending = new Map<
  string,
  {
    config: InternalAxiosRequestConfig
    resolve: (response: AxiosResponse) => void
  }
>()
const channel = channelSchema.parse({
  id: 42,
  type: 1,
  key: '',
  status: 1,
  name: 'Media tests',
  models: 'image-a,image-b,image-c,image-d,image-e,image-f',
  created_time: 0,
  test_time: 0,
  response_time: 0,
  balance_updated_time: 0,
})

function Harness(props: { open?: boolean }) {
  const { setCurrentRow } = useChannels()
  useEffect(() => setCurrentRow(channel), [setCurrentRow])
  return (
    <ChannelTestDialog
      open={props.open ?? true}
      onOpenChange={() => undefined}
    />
  )
}

function finish(model: string) {
  const request = pending.get(model)
  if (!request) throw new Error(`No pending request for ${model}`)
  request.resolve({
    config: request.config,
    status: 200,
    statusText: 'OK',
    headers: new AxiosHeaders(),
    data: { success: true, time: 180 },
  })
}

beforeEach(() => {
  pending.clear()
  api.defaults.adapter = (config) =>
    new Promise((resolve) => {
      pending.set(String(config.params?.model), { config, resolve })
    })
})

afterEach(() => {
  cleanup()
  api.defaults.adapter = originalAdapter
  pending.clear()
  vi.restoreAllMocks()
})

it('gives explicit long bounded timeout and independent cancellation to each test request', async () => {
  const controller = new AbortController()
  // The transport boundary is the contract: the real Axios request must carry the signal.
  const request = testChannel(
    42,
    { model: 'image-a', endpoint_type: 'image-generation' },
    { signal: controller.signal }
  )
  await waitFor(() => expect(pending.has('image-a')).toBe(true))
  const pendingRequest = pending.get('image-a')
  expect(pendingRequest).toBeDefined()
  if (!pendingRequest) throw new Error('image-a request was not pending')
  const config = pendingRequest.config
  expect(config.signal).toBe(controller.signal)
  expect(config.disableDuplicate).toBe(true)
  expect(config.timeout).toBeGreaterThanOrEqual(10 * 60_000)
  expect(config.timeout).toBeLessThanOrEqual(20 * 60_000)
  finish('image-a')
  await request
})

it('aborts only the pending row, counts failure, continues the next batch and rejects late success', async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChannelsProvider>
        <Harness />
      </ChannelsProvider>
    </QueryClientProvider>
  )
  fireEvent.click(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  )
  await waitFor(() => expect(pending.size).toBe(5))
  const row = screen.getByText('image-a').closest('tr')
  expect(row).not.toBeNull()
  if (!row) throw new Error('image-a row was not rendered')
  fireEvent.click(
    within(row).getByRole('button', { name: 'Stop testing image-a' })
  )
  const abortedRequest = pending.get('image-a')
  const continuingRequest = pending.get('image-b')
  expect(abortedRequest).toBeDefined()
  expect(continuingRequest).toBeDefined()
  if (!abortedRequest || !continuingRequest) {
    throw new Error('expected image-a and image-b requests to be pending')
  }
  expect(abortedRequest.config.signal?.aborted).toBe(true)
  expect(continuingRequest.config.signal?.aborted).toBe(false)
  expect(within(row).getByText('Failed')).toBeInTheDocument()
  expect(within(row).getByText('Test canceled')).toBeInTheDocument()
  await act(async () => {
    for (const model of ['image-b', 'image-c', 'image-d', 'image-e']) {
      finish(model)
    }
  })
  await waitFor(() => expect(pending.has('image-f')).toBe(true))
  await act(async () => {
    finish('image-f')
    finish('image-a')
  })
  expect(
    await screen.findByRole('button', { name: 'Delete failed models (1)' })
  ).toBeInTheDocument()
  expect(within(row).getByText('Failed')).toBeInTheDocument()
  expect(within(row).queryByText('Success')).not.toBeInTheDocument()
  client.clear()
})

it('cancels outstanding requests on unmount', async () => {
  const client = new QueryClient()
  const view = render(
    <QueryClientProvider client={client}>
      <ChannelsProvider>
        <Harness />
      </ChannelsProvider>
    </QueryClientProvider>
  )
  fireEvent.click(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  )
  await waitFor(() => expect(pending.size).toBe(5))
  const requests = [...pending.values()]
  view.unmount()
  expect(requests.every((request) => request.config.signal?.aborted)).toBe(true)
  await act(async () => {
    for (const model of pending.keys()) finish(model)
  })
  client.clear()
})

it('aborts on close and ignores late results after reopening', async () => {
  const client = new QueryClient()
  const content = (open: boolean) => (
    <QueryClientProvider client={client}>
      <ChannelsProvider>
        <Harness open={open} />
      </ChannelsProvider>
    </QueryClientProvider>
  )
  const view = render(content(true))
  fireEvent.click(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  )
  await waitFor(() => expect(pending.size).toBe(5))
  const requests = [...pending.values()]
  view.rerender(content(false))
  await waitFor(() =>
    expect(requests.every((request) => request.config.signal?.aborted)).toBe(
      true
    )
  )
  view.rerender(content(true))
  await act(async () => {
    for (const model of pending.keys()) finish(model)
  })
  expect(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  ).toBeEnabled()
  expect(screen.queryByText('Success')).not.toBeInTheDocument()
  expect(pending.has('image-f')).toBe(false)
  client.clear()
})

it('finishes the active batch after whole-batch stop without starting the next batch', async () => {
  const client = new QueryClient()
  render(
    <QueryClientProvider client={client}>
      <ChannelsProvider>
        <Harness />
      </ChannelsProvider>
    </QueryClientProvider>
  )
  fireEvent.click(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  )
  await waitFor(() => expect(pending.size).toBe(5))
  fireEvent.click(screen.getByRole('button', { name: 'Stop testing' }))
  expect(
    [...pending.values()].every((request) => !request.config.signal?.aborted)
  ).toBe(true)
  await act(async () => {
    for (const model of pending.keys()) finish(model)
  })
  expect(
    await screen.findByRole('button', { name: 'Test all 6 models' })
  ).toBeEnabled()
  expect(pending.has('image-f')).toBe(false)
  client.clear()
})
