import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { BlogMarkdown } from '../blog-markdown'

const content =
  '```interactive-html https://api.example.org server\n<button>Send</button>\n```'
const token = 'a'.repeat(43)
const clients: QueryClient[] = []

function reader(postId?: number) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  return render(
    <QueryClientProvider client={client}>
      <BlogMarkdown content={content} postId={postId} locale='tr' />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  Object.defineProperty(HTMLIFrameElement.prototype, 'credentialless', {
    configurable: true,
    value: false,
  })
})

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
  Reflect.deleteProperty(HTMLIFrameElement.prototype, 'credentialless')
})

it('keeps server previews inert when no published post context was supplied', () => {
  const post = vi.spyOn(api, 'post')
  reader()
  expect(document.querySelector('iframe')).toBeNull()
  expect(
    screen.getByText('Server examples are available on the published post.')
  ).toBeInTheDocument()
  expect(post).not.toHaveBeenCalled()
})

it('waits for a scoped reader grant before running author HTML', async () => {
  let resolve!: (value: unknown) => void
  const post = vi.spyOn(api, 'post').mockImplementation(
    () =>
      new Promise((done) => {
        resolve = done
      })
  )
  reader(42)
  expect(screen.getByRole('status')).toHaveTextContent(
    'Preparing server example…'
  )
  expect(document.querySelector('iframe')).toBeNull()
  await act(async () =>
    resolve({
      data: {
        success: true,
        data: {
          token,
          expires_at: Math.floor(Date.now() / 1000) + 300,
          methods: ['GET'],
        },
      },
    })
  )
  const source =
    (await screen.findByTitle('Interactive example')).getAttribute('srcdoc') ??
    ''
  expect(post).toHaveBeenCalledWith(
    '/api/blog/proxy?grant=1',
    {
      post_id: 42,
      locale: 'tr',
      html: '<button>Send</button>',
      origin: 'https://api.example.org',
    },
    expect.objectContaining({ headers: { 'X-Blog-Reader': '1' } })
  )
  expect(source).toContain(`/api/blog/proxy?cap=${token}&url=`)
  expect(source).toContain(
    `connect-src ${window.location.origin}/api/blog/proxy;`
  )
  expect(source).toContain("form-action 'none'")
})

it('shows a grant failure without author execution and renews only after the reader retries', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockRejectedValueOnce(new Error('403'))
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          token,
          expires_at: Math.floor(Date.now() / 1000) + 300,
          methods: ['GET'],
        },
      },
    })
  reader(42)
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Server example access could not be prepared.'
  )
  expect(document.querySelector('iframe')).toBeNull()
  expect(post).toHaveBeenCalledTimes(1)
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByTitle('Interactive example')).toHaveAttribute(
    'credentialless'
  )
  expect(post).toHaveBeenCalledTimes(2)
})

it('removes an expired server frame instead of silently re-running author code', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        token,
        expires_at: Math.floor(Date.now() / 1000) - 1,
        methods: ['GET'],
      },
    },
  })
  reader(42)
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Server example access expired. Reload the example to continue.'
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it('aborts a pending grant when the reader leaves the post', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockImplementation(() => new Promise(() => {}))
  const view = reader(42)
  await waitFor(() => expect(post).toHaveBeenCalledTimes(1))
  const signal = post.mock.calls[0][2]?.signal
  expect(signal?.aborted).toBe(false)
  view.unmount()
  expect(signal?.aborted).toBe(true)
})

it('discards the previous frame and obtains a new grant when post or locale changes', async () => {
  const nextToken = 'b'.repeat(43)
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          token,
          expires_at: Math.floor(Date.now() / 1000) + 300,
          methods: ['GET'],
        },
      },
    })
    .mockImplementationOnce(() => new Promise(() => {}))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  const view = render(
    <QueryClientProvider client={client}>
      <BlogMarkdown content={content} postId={42} locale='tr' />
    </QueryClientProvider>
  )
  expect(await screen.findByTitle('Interactive example')).toHaveAttribute(
    'srcdoc',
    expect.stringContaining(token)
  )
  view.rerender(
    <QueryClientProvider client={client}>
      <BlogMarkdown content={content} postId={43} locale='en' />
    </QueryClientProvider>
  )
  expect(document.querySelector('iframe')).toBeNull()
  expect(screen.getByRole('status')).toBeInTheDocument()
  await waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(post.mock.calls[1][1]).toEqual(
    expect.objectContaining({ post_id: 43, locale: 'en' })
  )
  // A completed grant from the old query cannot re-run its old author frame.
  client.setQueryData(
    [
      'blog-reader-grant',
      42,
      'tr',
      'https://api.example.org',
      '<button>Send</button>',
    ],
    { token: nextToken, expires_at: Math.floor(Date.now() / 1000) + 300 }
  )
  expect(document.querySelector('iframe')).toBeNull()
})

it('expires an active frame at the server deadline and renews only on manual retry', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-12-30T12:00:00Z'))
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValueOnce({
      data: {
        success: true,
        data: { token, expires_at: Date.now() / 1000 + 2, methods: ['GET'] },
      },
    })
    .mockImplementationOnce(async () => ({
      data: {
        success: true,
        data: {
          token: 'b'.repeat(43),
          // The renewed grant is issued after the test returns to real time.
          expires_at: Math.floor(Date.now() / 1000) + 300,
          methods: ['GET'],
        },
      },
    }))
  reader(42)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  expect(screen.getByTitle('Interactive example')).toBeInTheDocument()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(2000)
  })
  expect(document.querySelector('iframe')).toBeNull()
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Server example access expired.'
  )
  expect(post).toHaveBeenCalledTimes(1)
  // Only the deadline needs virtual time. RTL's async interaction wrapper drains
  // real macrotasks; leaving those frozen would stall the manual retry fixture.
  vi.useRealTimers()
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByTitle('Interactive example')).toHaveAttribute(
    'srcdoc',
    expect.stringContaining('b'.repeat(43))
  )
  expect(post).toHaveBeenCalledTimes(2)
})
