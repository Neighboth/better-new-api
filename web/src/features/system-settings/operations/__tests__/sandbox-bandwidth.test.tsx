import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { PlaygroundSettingsSection } from '../playground-settings-section'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), put: vi.fn() } }))

const clients: QueryClient[] = []
const actions: HTMLElement[] = []

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  for (const action of actions.splice(0)) action.remove()
  vi.resetAllMocks()
})

function renderSettings() {
  vi.mocked(api.get).mockResolvedValue({ data: { success: true, data: [] } })
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  const action = document.createElement('div')
  actions.push(action)
  document.body.append(action)
  render(
    <QueryClientProvider client={client}>
      <SettingsPageProvider actionsContainer={action}>
        <PlaygroundSettingsSection
          defaultValues={{ promptOptimizerModel: 'optimizer' }}
        />
      </SettingsPageProvider>
    </QueryClientProvider>
  )
}

test('sandbox upload and download values and units save independently', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Sandbox/ }))
  const upload = screen.getByRole('spinbutton', {
    name: 'Sandbox upload bandwidth',
  })
  await user.clear(upload)
  await user.type(upload, '2')
  await user.click(
    screen.getByRole('combobox', { name: 'Upload bandwidth unit' })
  )
  await user.click(await screen.findByRole('option', { name: 'MiB/s' }))
  const download = screen.getByRole('spinbutton', {
    name: 'Sandbox download bandwidth',
  })
  await user.clear(download)
  await user.type(download, '512')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      '/api/option/bulk',
      expect.objectContaining({
        options: expect.objectContaining({
          'playground_setting.code_exec_upload_bandwidth_value': '2',
          'playground_setting.code_exec_upload_bandwidth_unit': 'MiB/s',
          'playground_setting.code_exec_download_bandwidth_value': '512',
          'playground_setting.code_exec_download_bandwidth_unit': 'KiB/s',
        }),
      })
    )
  )
})

test('switching to bit rates validates the selected unit and saves it separately from byte rates', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Sandbox/ }))
  const upload = screen.getByRole('spinbutton', {
    name: 'Sandbox upload bandwidth',
  })
  const unit = screen.getByRole('combobox', { name: 'Upload bandwidth unit' })
  await user.click(unit)
  await user.click(screen.getByRole('option', { name: 'Gbps' }))
  expect(upload).toHaveAttribute('aria-invalid', 'true')
  await user.clear(upload)
  await user.type(upload, '8')
  expect(upload).toHaveAttribute('aria-invalid', 'false')
  await user.click(unit)
  await user.click(screen.getByRole('option', { name: 'kbps' }))
  expect(upload).toHaveAttribute('aria-invalid', 'true')
  await user.click(unit)
  await user.click(screen.getByRole('option', { name: 'Mbps' }))
  await user.click(
    screen.getByRole('combobox', { name: 'Download bandwidth unit' })
  )
  await user.click(screen.getByRole('option', { name: 'MB/s' }))
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() =>
    expect(api.put).toHaveBeenCalledWith(
      '/api/option/bulk',
      expect.objectContaining({
        options: expect.objectContaining({
          'playground_setting.code_exec_upload_bandwidth_value': '8',
          'playground_setting.code_exec_upload_bandwidth_unit': 'Mbps',
          'playground_setting.code_exec_download_bandwidth_value': '1024',
          'playground_setting.code_exec_download_bandwidth_unit': 'MB/s',
        }),
      })
    )
  )
})

test('an empty or excessive sandbox bandwidth is invalid and cannot be saved', async () => {
  renderSettings()
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: /Sandbox/ }))
  const upload = screen.getByRole('spinbutton', {
    name: 'Sandbox upload bandwidth',
  })
  await user.clear(upload)
  expect(upload).toHaveAttribute('aria-invalid', 'true')
  await user.click(screen.getByRole('button', { name: 'Save Changes' }))
  expect(api.put).not.toHaveBeenCalled()
  await user.type(upload, '1048577')
  expect(upload).toHaveAttribute('aria-invalid', 'true')
})
