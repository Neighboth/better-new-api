import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  AxiosError,
  AxiosHeaders,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/http-client'
import { useAuthStore } from '@/stores/auth-store'

import { UserArchiveDownload } from '../components/user-archive-download'

const originalAdapter = api.defaults.adapter
const network =
  vi.fn<(config: InternalAxiosRequestConfig) => Promise<AxiosResponse>>()
const savedFiles: string[] = []

function renderDownload(role = 1) {
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  const view = render(
    <QueryClientProvider client={client}>
      <UserArchiveDownload
        userId={42}
        targetRole={role}
        username='Archived User'
      />
    </QueryClientProvider>
  )
  return { ...view, client }
}

function archiveResponse(config: InternalAxiosRequestConfig): AxiosResponse {
  const type =
    config.params?.format === 'tar.gz' ? 'application/gzip' : 'application/zip'
  return {
    config,
    status: 200,
    statusText: 'OK',
    headers: new AxiosHeaders({ 'content-type': type }),
    data: new Blob(['fixture archive'], { type }),
  }
}

beforeEach(() => {
  useAuthStore.getState().auth.reset()
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'operator',
    role: 10,
    permissions: {
      admin_permissions: { user: { read: true }, log: { read: true } },
    },
  })
  api.defaults.adapter = network
  network.mockImplementation(async (config) => archiveResponse(config))
  savedFiles.length = 0
  vi.stubGlobal(
    'URL',
    Object.assign(URL, {
      createObjectURL: vi.fn(() => 'blob:private-archive'),
      revokeObjectURL: vi.fn(),
    })
  )
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(
    function (this: HTMLAnchorElement) {
      savedFiles.push(this.download)
    }
  )
})

afterEach(() => {
  cleanup()
  api.defaults.adapter = originalAdapter
  useAuthStore.getState().auth.reset()
  network.mockReset()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it.each([
  {
    name: 'missing log permission',
    role: 10,
    target: 1,
    user: true,
    log: false,
  },
  {
    name: 'missing user permission',
    role: 10,
    target: 1,
    user: false,
    log: true,
  },
  { name: 'equal role', role: 10, target: 10, user: true, log: true },
  {
    name: 'root targeting root',
    role: 100,
    target: 100,
    user: true,
    log: true,
  },
])('hides the archive action for $name', (entry) => {
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'operator',
    role: entry.role,
    permissions: {
      admin_permissions: {
        user: { read: entry.user },
        log: { read: entry.log },
      },
    },
  })
  renderDownload(entry.target)
  expect(
    screen.queryByRole('button', { name: 'Download user archive' })
  ).not.toBeInTheDocument()
  expect(network).not.toHaveBeenCalled()
})

it('requires explicit confirmation, offers only supported formats and saves the selected archive', async () => {
  const user = userEvent.setup()
  const view = renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog', {
    name: 'Download user archive',
  })
  expect(within(dialog).getByText(/Sensitive account data/)).toBeVisible()
  expect(within(dialog).getByText(/RAR and 7Z/)).toBeVisible()
  const format = within(dialog).getByRole('combobox', {
    name: 'Archive format',
  })
  await user.click(format)
  const menu = await screen.findByRole('listbox')
  expect(
    within(menu)
      .getAllByRole('option')
      .map((option) => option.textContent)
  ).toEqual(['ZIP', 'TAR', 'TAR.GZ'])
  expect(dialog).not.toContainElement(menu)
  expect(network).not.toHaveBeenCalled()
  await user.click(within(menu).getByRole('option', { name: 'TAR.GZ' }))
  await waitFor(() => expect(format).toHaveFocus())
  expect(format).toHaveTextContent('TAR.GZ')
  await user.click(
    within(dialog).getByRole('button', { name: 'Download archive' })
  )
  await waitFor(() => expect(savedFiles).toEqual(['user-42-archive.tar.gz']))
  const config = network.mock.calls[0][0]
  expect(config.url).toBe('/api/user/42/archive')
  expect(config.params).toEqual({ format: 'tar.gz' })
  expect(config.responseType).toBe('blob')
  expect(config.withCredentials).toBe(true)
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:private-archive')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  const mutations = view.client.getMutationCache().getAll()
  expect(mutations).toHaveLength(1)
  expect(mutations[0].state.status).toBe('success')
  expect(mutations[0].state.data).toBeUndefined()
  expect(document.querySelector('a[download]')).toBeNull()
})

it('keeps keyboard format selection inside the archive modal and returns focus on Escape', async () => {
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog')
  const format = within(dialog).getByRole('combobox', {
    name: 'Archive format',
  })
  format.focus()
  await user.keyboard('{ArrowDown}')
  expect(await screen.findByRole('listbox')).toBeVisible()
  expect(format).toHaveAttribute('aria-expanded', 'true')
  await user.keyboard('{End}{Enter}')
  await waitFor(() => expect(format).toHaveTextContent('TAR.GZ'))
  await user.keyboard('{ArrowDown}{Escape}')
  await waitFor(() => expect(format).toHaveFocus())
  expect(dialog).toBeVisible()
  expect(network).not.toHaveBeenCalled()
})

it('blocks duplicate submissions while pending and cancels without saving a late response', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('button', { name: 'Download archive' })
  )
  await waitFor(() => expect(network).toHaveBeenCalledOnce())
  const pending = within(dialog).getByRole('button', {
    name: 'Preparing archive…',
  })
  expect(pending).toBeDisabled()
  expect(within(dialog).getByRole('combobox')).toBeDisabled()
  await user.click(pending)
  expect(network).toHaveBeenCalledOnce()
  const config = network.mock.calls[0][0]
  await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  expect(config.signal?.aborted).toBe(true)
  await act(async () => {
    finish(archiveResponse(config))
  })
  expect(savedFiles).toEqual([])
})

it('localizes a coded JSON Blob error without exposing storage paths and permits a manual retry', async () => {
  network.mockImplementationOnce(async (config) => {
    const text =
      '{"code":"USER_ARCHIVE_BUSY","message":"private C:/storage/secret"}'
    const data = Object.assign(new Blob([text], { type: 'application/json' }), {
      text: async () => text,
    })
    throw new AxiosError(
      'Request failed',
      'ERR_BAD_REQUEST',
      config,
      undefined,
      {
        config,
        status: 429,
        statusText: 'Busy',
        headers: new AxiosHeaders(),
        data,
      }
    )
  })
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('button', { name: 'Download archive' })
  )
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'Another archive is being prepared or downloaded. Try again later.'
  )
  expect(document.body).not.toHaveTextContent('C:/storage/secret')
  expect(savedFiles).toEqual([])
  expect(network).toHaveBeenCalledOnce()
  await user.click(
    within(dialog).getByRole('button', { name: 'Download archive' })
  )
  await waitFor(() => expect(savedFiles).toEqual(['user-42-archive.zip']))
})

it('rejects an HTML success response instead of downloading an invalid archive', async () => {
  network.mockImplementationOnce(async (config) => ({
    ...archiveResponse(config),
    headers: new AxiosHeaders({ 'content-type': 'text/html' }),
    data: new Blob(['login page'], { type: 'text/html' }),
  }))
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('button', { name: 'Download archive' })
  )
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'The user archive could not be downloaded. Please try again.'
  )
  expect(savedFiles).toEqual([])
})

it('aborts an in-flight archive when the user detail is unmounted', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  const view = renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  await user.click(
    within(await screen.findByRole('dialog')).getByRole('button', {
      name: 'Download archive',
    })
  )
  await waitFor(() => expect(network).toHaveBeenCalledOnce())
  const config = network.mock.calls[0][0]
  view.unmount()
  expect(config.signal?.aborted).toBe(true)
  await act(async () => {
    finish(archiveResponse(config))
  })
  expect(savedFiles).toEqual([])
})

it('keeps the pending controls locked when two clicks arrive before React renders', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  const dialog = await screen.findByRole('dialog')
  const download = within(dialog).getByRole('button', {
    name: 'Download archive',
  })
  await act(async () => {
    download.click()
    download.click()
  })
  expect(network).toHaveBeenCalledOnce()
  expect(
    await within(dialog).findByRole('button', { name: 'Preparing archive…' })
  ).toBeDisabled()
  expect(within(dialog).getByRole('combobox')).toBeDisabled()
  const config = network.mock.calls[0][0]
  await act(async () => {
    finish(archiveResponse(config))
  })
  await waitFor(() => expect(savedFiles).toEqual(['user-42-archive.zip']))
})

it.each(['constructor', '__proto__'])(
  'uses a safe generic error for the unrecognized server code %s',
  async (code) => {
    network.mockImplementationOnce(async (config) => {
      throw new AxiosError(
        'Request failed',
        'ERR_BAD_RESPONSE',
        config,
        undefined,
        {
          config,
          status: 500,
          statusText: 'Error',
          headers: new AxiosHeaders(),
          data: { code },
        }
      )
    })
    const user = userEvent.setup()
    renderDownload()
    await user.click(
      screen.getByRole('button', { name: 'Download user archive' })
    )
    const dialog = await screen.findByRole('dialog')
    await user.click(
      within(dialog).getByRole('button', { name: 'Download archive' })
    )
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'The user archive could not be downloaded. Please try again.'
    )
    expect(savedFiles).toEqual([])
  }
)

it('aborts without saving when the operator account changes during preparation', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  await user.click(
    within(await screen.findByRole('dialog')).getByRole('button', {
      name: 'Download archive',
    })
  )
  await waitFor(() => expect(network).toHaveBeenCalledOnce())
  const config = network.mock.calls[0][0]
  await act(async () => {
    useAuthStore.getState().auth.setUser({
      id: 8,
      username: 'other-operator',
      role: 10,
      permissions: {
        admin_permissions: { user: { read: true }, log: { read: true } },
      },
    })
  })
  expect(config.signal?.aborted).toBe(true)
  await act(async () => {
    finish(archiveResponse(config))
  })
  expect(savedFiles).toEqual([])
})

it('aborts and hides the archive action when log permission is revoked during preparation', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  await user.click(
    within(await screen.findByRole('dialog')).getByRole('button', {
      name: 'Download archive',
    })
  )
  await waitFor(() => expect(network).toHaveBeenCalledOnce())
  const config = network.mock.calls[0][0]
  await act(async () => {
    useAuthStore.getState().auth.setUser({
      id: 7,
      username: 'operator',
      role: 10,
      permissions: {
        admin_permissions: { user: { read: true }, log: { read: false } },
      },
    })
  })
  expect(config.signal?.aborted).toBe(true)
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Download user archive' })
  ).not.toBeInTheDocument()
  await act(async () => {
    finish(archiveResponse(config))
  })
  expect(savedFiles).toEqual([])
})

it('aborts the old target archive when a different user detail replaces it', async () => {
  let finish!: (response: AxiosResponse) => void
  network.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      })
  )
  const user = userEvent.setup()
  const view = renderDownload()
  await user.click(
    screen.getByRole('button', { name: 'Download user archive' })
  )
  await user.click(
    within(await screen.findByRole('dialog')).getByRole('button', {
      name: 'Download archive',
    })
  )
  await waitFor(() => expect(network).toHaveBeenCalledOnce())
  const config = network.mock.calls[0][0]
  view.rerender(
    <QueryClientProvider client={view.client}>
      <UserArchiveDownload
        userId={43}
        targetRole={1}
        username='Different user'
      />
    </QueryClientProvider>
  )
  expect(config.signal?.aborted).toBe(true)
  await act(async () => {
    finish(archiveResponse(config))
  })
  expect(savedFiles).toEqual([])
  expect(network).toHaveBeenCalledOnce()
})
