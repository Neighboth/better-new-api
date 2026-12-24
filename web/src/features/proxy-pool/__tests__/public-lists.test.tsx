import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { ProxyPool } from '..'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))
vi.mock('@/components/layout', () => {
  const SectionPageLayout = Object.assign(
    (props: { children: ReactNode }) => <div>{props.children}</div>,
    {
      Title: (props: { children: ReactNode }) => <h1>{props.children}</h1>,
      Content: (props: { children: ReactNode }) => (
        <main>{props.children}</main>
      ),
    }
  )
  return { SectionPageLayout }
})

let client: QueryClient | undefined

function renderPool(empty = false, unknownProtocol = false) {
  const channel = {
    id: 101,
    name: 'Anonymous fixture',
    type: 65,
    status: 1,
    group: 'default',
    multi_key_size: 1,
    assigned_keys: 0,
  }
  vi.mocked(api.get).mockImplementation(async (url) => {
    let data: unknown = []
    if (url === '/api/proxy-pool/channels') data = [channel]
    if (String(url).startsWith('/api/proxy-pool/public-lists?')) {
      const page =
        new URL(String(url), 'http://fixture.test').searchParams.get('page') ===
        '2'
          ? 2
          : 1
      data = {
        page,
        page_size: 20,
        total: empty ? 0 : 21,
        check_scope: 'egress_only',
        items: empty
          ? []
          : [
              {
                id: page,
                source_name: 'Maintained SOCKS feed',
                protocol: unknownProtocol ? '' : 'socks5',
                host: `192.0.2.${page}`,
                port: '1080',
                egress_ip: `203.0.113.${page}`,
                latency_ms: 37,
                last_tested_at: 1797790000,
                throughput_mbps: page === 1 ? 2500 : null,
                speed_measured_at: page === 1 ? 1797790000 : undefined,
              },
            ],
      }
    }
    if (String(url).includes('/detail?')) {
      data = {
        channel,
        assignments: [],
        assignments_total: 0,
        assignments_page: 1,
        assignments_page_size: 20,
        cooldowns: {},
        events: [],
        global_events: [],
      }
    }
    return { data: { success: true, data } }
  })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <ProxyPool />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  client?.clear()
  vi.resetAllMocks()
})

describe('Public proxy list observations in channel details', () => {
  it('shows measured units and independent server-side pages without claiming channel eligibility', async () => {
    renderPool()
    const user = userEvent.setup()
    const row = await screen.findByRole('row', { name: /Anonymous fixture/ })
    await user.click(
      within(row).getByRole('button', { name: 'Channel detail' })
    )
    const section = await screen.findByRole('region', { name: 'Proxy Lists' })
    const table = within(section).getByRole('table', { name: 'Proxy Lists' })
    expect(within(table).getByText('203.0.113.1')).toBeVisible()
    expect(within(table).getByText('SOCKS5')).toBeVisible()
    expect(within(table).getByText('1080')).toBeVisible()
    expect(within(table).getByText('37 ms')).toBeVisible()
    expect(within(table).getByText('2.50 Gbps')).toBeVisible()
    expect(section).toHaveTextContent('Channel validation is pending')
    expect(
      within(section).getByRole('button', { name: 'Previous' })
    ).toBeDisabled()
    await waitFor(() =>
      expect(
        within(section).getByRole('button', { name: 'Next' })
      ).toBeEnabled()
    )
    await user.click(within(section).getByRole('button', { name: 'Next' }))
    expect(await within(section).findByText('203.0.113.2')).toBeVisible()
    expect(within(section).queryByText('203.0.113.1')).not.toBeInTheDocument()
    expect(within(section).queryByText('2.50 Gbps')).not.toBeInTheDocument()
    expect(within(section).getByText('—')).toBeVisible()
    expect(within(section).getByRole('button', { name: 'Next' })).toBeDisabled()
    expect(api.get).toHaveBeenCalledWith(
      expect.stringContaining('page=2&page_size=20')
    )
    expect(api.get).toHaveBeenCalledWith(
      expect.stringContaining('include_public=0')
    )
  })

  it('shows an explicit empty state and disabled navigation instead of invented active rows', async () => {
    renderPool(true)
    const row = await screen.findByRole('row', { name: /Anonymous fixture/ })
    await userEvent
      .setup()
      .click(within(row).getByRole('button', { name: 'Channel detail' }))
    const section = await screen.findByRole('region', { name: 'Proxy Lists' })
    expect(
      within(section).getByText(
        'No recent successful public-proxy egress checks'
      )
    ).toBeVisible()
    expect(within(section).queryByRole('table')).not.toBeInTheDocument()
    expect(within(section).getByRole('button', { name: 'Next' })).toBeDisabled()
  })

  it('leaves the type cell blank when the source does not establish a protocol', async () => {
    renderPool(false, true)
    const channelRow = await screen.findByRole('row', {
      name: /Anonymous fixture/,
    })
    await userEvent
      .setup()
      .click(within(channelRow).getByRole('button', { name: 'Channel detail' }))
    const section = await screen.findByRole('region', { name: 'Proxy Lists' })
    const proxyRow = within(
      within(section).getByRole('table', { name: 'Proxy Lists' })
    )
      .getByText('203.0.113.1')
      .closest('tr')
    expect(proxyRow).not.toBeNull()
    expect(
      within(proxyRow as HTMLElement).getAllByRole('cell')[1]
    ).toBeEmptyDOMElement()
  })
})
