import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, within } from '@testing-library/react'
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

function renderPool(tunnelCount?: number) {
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
              status: 1,
              group: 'default',
              multi_key_size: 1,
              assigned_keys: 0,
              psiphon_enabled: true,
              psiphon_status: 'connected',
              psiphon_tunnel_count: tunnelCount,
              psiphon_target_tunnels: 24,
              vpngate_active_slots: 2,
              vpngate_target_slots: 4,
            },
          ],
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
              status: 'connected',
              tunnel_count: tunnelCount,
              target_tunnels: 24,
            },
            vpngate: {
              active_slots: 2,
              target_slots: 4,
              warming_slots: 0,
              slots: [],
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
  it('shows observed Psiphon tunnels in the row and detail without presenting a configured target as active', async () => {
    renderPool(3)
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(within(row).getByText(/Psiphon 3 · VPNGate 2\/4/)).toBeVisible()
    expect(row).not.toHaveTextContent('3/24')
    const user = userEvent.setup()
    await user.click(
      within(row).getByRole('button', { name: 'Channel detail' })
    )
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByText('3 tunnels')).toBeVisible()
    expect(dialog).not.toHaveTextContent('3 / 24')
  })

  it('does not infer Psiphon connections from a configured target when no count is observed', async () => {
    renderPool()
    const row = await screen.findByRole('row', {
      name: /Authorized tunnel channel/,
    })
    expect(within(row).getByText(/Psiphon 0 · VPNGate 2\/4/)).toBeVisible()
    expect(row).not.toHaveTextContent('Psiphon 24')
  })
})
