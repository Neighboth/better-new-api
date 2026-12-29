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

const clients: QueryClient[] = []

function renderPool(
  tunnelCount?: number,
  target: number | null = 4,
  channelStatus = 1
) {
  const connected = (tunnelCount ?? 0) > 0 && channelStatus === 1
  let psiphonStatus = 'channel_disabled'
  if (channelStatus === 1) {
    psiphonStatus = connected ? 'connected' : 'reconnecting'
  }
  vi.mocked(api.get).mockImplementation(async (url) => {
    if (url === '/api/proxy-pool/channels') {
      return {
        data: {
          success: true,
          data: [
            {
              id: 1,
              name: 'Authorized tunnel channel',
              type: 65,
              status: channelStatus,
              group: 'default',
              multi_key_size: 1,
              assigned_keys: 0,
              psiphon_enabled: true,
              psiphon_status: psiphonStatus,
              psiphon_tunnel_count: connected ? tunnelCount : 0,
              psiphon_target_tunnels: 24,
              vpngate_active_slots: channelStatus === 1 ? 2 : 0,
              vpngate_target_slots: target ?? undefined,
            },
          ],
        },
      }
    }
    if (String(url).startsWith('/api/proxy-pool/public-lists?')) {
      return {
        data: {
          success: true,
          data: {
            items: [],
            total: 0,
            page: 1,
            page_size: 20,
            check_scope: 'egress_only',
          },
        },
      }
    }
    if (String(url).includes('/detail?')) {
      return {
        data: {
          success: true,
          data: {
            channel: {
              id: 1,
              name: 'Authorized tunnel channel',
              type: 65,
              status: channelStatus,
              group: 'default',
              multi_key_size: 1,
            },
            assignments: [],
            assignments_total: 0,
            assignments_page: 1,
            assignments_page_size: 20,
            cooldowns: {},
            events: [],
            global_events: [],
            psiphon: {
              enabled: true,
              status: psiphonStatus,
              tunnel_count: connected ? tunnelCount : 0,
              egress_ip: connected ? '192.0.2.7' : '',
              region: 'US',
              target_tunnels: 24,
              exits:
                connected && tunnelCount && tunnelCount > 0
                  ? [
                      {
                        index: 0,
                        egress_ip: '192.0.2.7',
                        region: 'US',
                        latency_ms: 45,
                      },
                      {
                        index: 1,
                        egress_ip: '198.51.100.4',
                        region: 'US',
                        latency_ms: 61,
                      },
                      {
                        index: 2,
                        egress_ip: '203.0.113.9',
                        region: 'US',
                        latency_ms: 77,
                      },
                    ].slice(0, tunnelCount)
                  : [],
            },
            vpngate: {
              active_slots: channelStatus === 1 ? 2 : 0,
              target_slots: target ?? undefined,
              warming_slots: 0,
              slots:
                channelStatus === 1
                  ? [
                      {
                        slot_index: 0,
                        proxy_url: 'vpngate://slot-0',
                        host_name: 'feed-server',
                        ip: '203.0.113.50',
                        egress_ip: '198.51.100.50',
                        country: 'US',
                        sessions: 1,
                        latency_ms: 30,
                        inflight: 0,
                        status: 'connected',
                        cooldown_sec: 0,
                      },
                    ]
                  : [],
            },
          },
        },
      }
    }
    return { data: { success: true, data: [] } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <ProxyPool />
    </QueryClientProvider>
  )
}

afterEach(() => {
  cleanup()
  for (const client of clients.splice(0)) client.clear()
  vi.resetAllMocks()
})

describe('Observed tunnel counts', () => {
  it('shows observed Psiphon tunnels in the row and per-exit detail rows instead of a configured target', async () => {
    renderPool(3)
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(
      within(row).getByText(
        /Psiphon 3\/24 · VPNGate 2\/4 · WARP 0\/1 · Proxy Lists 0/
      )
    ).toBeVisible()
    expect(row).not.toHaveTextContent('Psiphon 24/24')
    const user = userEvent.setup()
    await user.click(
      within(row).getByRole('button', { name: 'Channel detail' })
    )
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText(/3 tunnels/)).toBeVisible()
    const table = within(dialog).getByRole('table', {
      name: 'Psiphon Primary Tunnel Pool',
    })
    expect(within(table).getByText('192.0.2.7')).toBeVisible()
    expect(within(table).getByText('198.51.100.4')).toBeVisible()
    expect(within(table).getByText('203.0.113.9')).toBeVisible()
    expect(within(table).getByText('45 ms')).toBeVisible()
    expect(within(table).getByText('61 ms')).toBeVisible()
    expect(within(table).getByText('Exit IP')).toBeVisible()
    expect(within(table).getAllByRole('row')).toHaveLength(4)
    expect(dialog).not.toHaveTextContent('3 / 24')
    const vpnTable = within(dialog).getByRole('table', {
      name: 'VPNGate Backup Tunnel Pool',
    })
    expect(within(vpnTable).getByText('Exit IP')).toBeVisible()
    expect(within(vpnTable).getByText('Region')).toBeVisible()
    expect(within(vpnTable).getByText('Latency')).toBeVisible()
    expect(within(vpnTable).getByText('198.51.100.50')).toBeVisible()
    expect(within(vpnTable).getByText('30ms')).toBeVisible()
    expect(within(vpnTable).queryByText('203.0.113.50')).toBeNull()
  })

  it('does not invent a VPNGate target or show a stale IP when there are no observations', async () => {
    renderPool(0, null)
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(row).toHaveTextContent(
      'Psiphon 0/24 · VPNGate 2/24 · WARP 0/1 · Proxy Lists 0'
    )
    await userEvent
      .setup()
      .click(within(row).getByRole('button', { name: 'Channel detail' }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText('0 tunnels')).toBeVisible()
    expect(
      within(dialog).getByText('No observed tunnel exits yet')
    ).toBeVisible()
    expect(dialog).not.toHaveTextContent('192.0.2.7')
    expect(dialog).not.toHaveTextContent('2 / 24')
  })

  it('does not infer Psiphon connections from a configured target when no count is observed', async () => {
    renderPool()
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(
      within(row).getByText(
        /Psiphon 0\/24 · VPNGate 2\/4 · WARP 0\/1 · Proxy Lists 0/
      )
    ).toBeVisible()
    expect(row).not.toHaveTextContent('Psiphon 24')
  })

  it('updates the channel row tag from live detail telemetry instead of a stale 0/24', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/proxy-pool/channels') {
        return {
          data: {
            success: true,
            data: [
              {
                id: 1,
                name: 'Live telemetry channel',
                type: 65,
                status: 1,
                group: 'default',
                multi_key_size: 1,
                assigned_keys: 0,
                psiphon_enabled: true,
                psiphon_status: 'vpngate_only',
                vpngate_active_slots: 0,
                vpngate_target_slots: 24,
              },
            ],
          },
        }
      }
      if (String(url).startsWith('/api/proxy-pool/public-lists?')) {
        return {
          data: {
            success: true,
            data: {
              items: [],
              total: 0,
              page: 1,
              page_size: 20,
              check_scope: 'egress_only',
            },
          },
        }
      }
      return {
        data: {
          success: true,
          data: {
            channel: {
              id: 1,
              name: 'Live telemetry channel',
              type: 65,
              status: 1,
              group: 'default',
              multi_key_size: 1,
            },
            assignments: [],
            assignments_total: 0,
            assignments_page: 1,
            assignments_page_size: 20,
            cooldowns: {},
            events: [],
            global_events: [],
            psiphon: {
              enabled: true,
              status: 'vpngate_only',
              tunnel_count: 0,
              target_tunnels: 24,
              exits: [],
            },
            vpngate: {
              active_slots: 24,
              target_slots: 24,
              warming_slots: 0,
              slots: [],
            },
          },
        },
      }
    })
    const localClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(localClient)
    render(
      <QueryClientProvider client={localClient}>
        <ProxyPool />
      </QueryClientProvider>
    )
    const row = await screen.findByRole('row', {
      name: /Live telemetry channel/,
    })
    expect(row).toHaveTextContent('VPNGate 0/24')
    await userEvent
      .setup()
      .click(within(row).getByRole('button', { name: 'Channel detail' }))
    await waitFor(() =>
      expect(row).toHaveTextContent(
        'Psiphon 0/24 · VPNGate 24/24 · WARP 0/1 · Proxy Lists 0'
      )
    )
  })

  it('marks a disabled channel and hides tunnel actions without inventing live exits', async () => {
    renderPool(3, 4, 2)
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(within(row).getByText('Channel disabled')).toBeVisible()
    expect(row).not.toHaveTextContent('Psiphon 3')
    expect(
      within(row).queryByRole('button', {
        name: 'Rotate VPNGate + Psiphon IP',
      })
    ).not.toBeInTheDocument()
    expect(
      within(row).queryByRole('button', { name: 'Enable VPNGate + Psiphon' })
    ).not.toBeInTheDocument()
  })

  it('includes WARP and observed proxy-list totals in the assigned badge with consistent active/target counts', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/proxy-pool/channels') {
        return {
          data: {
            success: true,
            data: [
              {
                id: 1,
                name: 'Unified tunnel channel',
                type: 65,
                status: 1,
                group: 'default',
                multi_key_size: 1,
                assigned_keys: 0,
                psiphon_enabled: true,
                psiphon_status: 'connected',
                psiphon_tunnel_count: 3,
                vpngate_active_slots: 2,
                vpngate_target_slots: 24,
                warp_enabled: true,
                warp_status: 'connected',
                proxy_list_total: 18,
              },
            ],
          },
        }
      }
      if (String(url).startsWith('/api/proxy-pool/public-lists?')) {
        return {
          data: {
            success: true,
            data: {
              items: [],
              total: 18,
              page: 1,
              page_size: 20,
              check_scope: 'egress_only',
            },
          },
        }
      }
      return { data: { success: true, data: [] } }
    })
    const localClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(localClient)
    render(
      <QueryClientProvider client={localClient}>
        <ProxyPool />
      </QueryClientProvider>
    )
    const row = await screen.findByRole('row', {
      name: /Unified tunnel channel/,
    })
    await waitFor(() =>
      expect(row).toHaveTextContent(
        'Psiphon 3/24 · VPNGate 2/24 · WARP 1/1 · Proxy Lists 18'
      )
    )
  })

  it('includes WARP and Proxy Lists counts in the bind button hover info', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/proxy-pool/channels') {
        return {
          data: {
            success: true,
            data: [
              {
                id: 2,
                name: 'Unbound anon channel',
                type: 65,
                status: 1,
                group: 'default',
                multi_key_size: 1,
                assigned_keys: 0,
                psiphon_enabled: false,
                psiphon_tunnel_count: 0,
                psiphon_target_tunnels: 24,
                vpngate_active_slots: 0,
                vpngate_target_slots: 24,
                warp_enabled: true,
                warp_status: 'stopped',
                proxy_list_total: 5,
              },
            ],
          },
        }
      }
      if (String(url).startsWith('/api/proxy-pool/public-lists?')) {
        return {
          data: {
            success: true,
            data: {
              items: [],
              total: 5,
              page: 1,
              page_size: 20,
              check_scope: 'egress_only',
            },
          },
        }
      }
      return { data: { success: true, data: [] } }
    })
    const localClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    clients.push(localClient)
    render(
      <QueryClientProvider client={localClient}>
        <ProxyPool />
      </QueryClientProvider>
    )
    const row = await screen.findByRole('row', {
      name: /Unbound anon channel/,
    })
    const user = userEvent.setup()
    await user.hover(
      within(row).getByRole('button', {
        name: 'Enable VPNGate + Psiphon',
      })
    )
    expect(
      await screen.findByText(
        'Psiphon 0/24 · VPNGate 0/24 · WARP 0/1 · Proxy Lists 5'
      )
    ).toBeVisible()
  })
})
