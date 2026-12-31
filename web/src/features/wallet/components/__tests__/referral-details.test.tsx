import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { AffiliateRewardsCard } from '../affiliate-rewards-card'

const summary = {
  inviter_username: 'invited-me',
  inviter_reward: 1000000,
  invitee_reward: 500000,
  invitees_preview: ['first-person', 'second-person'],
  invitees_total: 2,
}
let measuredHeight = 32
const observers: ResizeObserverCallback[] = []
const originalConfig = useSystemConfigStore.getState().config
const owner = {
  id: 1,
  username: 'owner',
  quota: 0,
  used_quota: 0,
  request_count: 0,
  aff_quota: 0,
  aff_count: 2,
  aff_history_quota: 0,
  group: 'default',
}

beforeEach(() => {
  useSystemConfigStore.setState({
    config: { ...originalConfig, currency: { ...DEFAULT_CURRENCY_CONFIG } },
  })
  measuredHeight = 32
  vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockImplementation(
    function (this: HTMLElement) {
      return this.getAttribute('aria-label') === 'Invited users'
        ? measuredHeight
        : 0
    }
  )
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(32)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(callback: ResizeObserverCallback) {
        observers.push(callback)
      }
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  observers.length = 0
  useSystemConfigStore.setState({ config: originalConfig })
})

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  return render(
    <AffiliateRewardsCard
      user={owner}
      affiliateLink='https://example.test/register?aff=owner'
      onTransfer={vi.fn()}
    />,
    {
      wrapper: (props) => (
        <QueryClientProvider client={client}>
          {props.children}
        </QueryClientProvider>
      ),
    }
  )
}

test('short invitees show two reward amounts, inviter and comma names without opening a list request', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: summary } })
  renderCard()
  expect(await screen.findByText('invited-me')).toBeVisible()
  expect(screen.getByText('You receive').nextElementSibling).toHaveTextContent(
    /^\$2$/
  )
  expect(
    screen.getByText('Your invitee receives').nextElementSibling
  ).toHaveTextContent(/^\$1$/)
  expect(screen.getByLabelText('Invited users')).toHaveTextContent(
    'first-person, second-person'
  )
  expect(screen.getByLabelText('Invited users')).toHaveClass('line-clamp-2')
  expect(
    screen.queryByRole('button', { name: 'See more' })
  ).not.toBeInTheDocument()
  expect(get).toHaveBeenCalledTimes(1)
})

test('measured two-line overflow opens a bullet list and fetches each requested server page', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('/invitees?')) {
      const second = String(url).includes('p=2&')
      return {
        data: {
          success: true,
          data: {
            items: second ? ['last-person'] : ['first-page-person'],
            total: 21,
            page: second ? 2 : 1,
            page_size: 20,
          },
        },
      }
    }
    return { data: { success: true, data: { ...summary, invitees_total: 21 } } }
  })
  renderCard()
  const more = await screen.findByRole('button', { name: 'See more' })
  await userEvent.click(more)
  const dialog = await screen.findByRole('dialog', { name: 'Invited users' })
  expect(await within(dialog).findByRole('listitem')).toHaveTextContent(
    'first-page-person'
  )
  expect(get).toHaveBeenCalledWith(
    '/api/user/self/referrals/invitees?p=1&page_size=20'
  )
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Next page' })
  )
  expect(await within(dialog).findByText('last-person')).toBeVisible()
  expect(get).toHaveBeenCalledWith(
    '/api/user/self/referrals/invitees?p=2&page_size=20'
  )
  expect(
    within(dialog).getByRole('button', { name: 'Next page' })
  ).toBeDisabled()
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(more).toHaveFocus()
})

test('resizing names from fitting to overflowing toggles See more without a count heuristic', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: summary },
  })
  renderCard()
  await screen.findByText('invited-me')
  expect(
    screen.queryByRole('button', { name: 'See more' })
  ).not.toBeInTheDocument()
  measuredHeight = 64
  act(() => {
    for (const observer of observers) observer([], {} as ResizeObserver)
  })
  expect(await screen.findByRole('button', { name: 'See more' })).toBeVisible()
  measuredHeight = 32
  act(() => {
    for (const observer of observers) observer([], {} as ResizeObserver)
  })
  await waitFor(() =>
    expect(
      screen.queryByRole('button', { name: 'See more' })
    ).not.toBeInTheDocument()
  )
})

test('empty referral data never invents inviter or invitee names', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        ...summary,
        inviter_username: null,
        invitees_preview: [],
        invitees_total: 0,
      },
    },
  })
  renderCard()
  expect(await screen.findByText('No invited users yet.')).toBeVisible()
  expect(screen.queryByText('Invited by')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'See more' })
  ).not.toBeInTheDocument()
})

test('failed summary remains an error with retry rather than a fake empty list', async () => {
  const get = vi.spyOn(api, 'get').mockRejectedValue(new Error('offline'))
  renderCard()
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Referral details could not be loaded.'
  )
  get.mockResolvedValue({ data: { success: true, data: summary } })
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('invited-me')).toBeVisible()
})

test('a pending invitee page shows loading and prevents duplicate page navigation', async () => {
  const response = {
    data: {
      success: true,
      data: { items: ['loaded-person'], total: 21, page: 1, page_size: 20 },
    },
  }
  let resolvePage!: (value: typeof response) => void
  const pendingPage = new Promise<typeof response>((resolve) => {
    resolvePage = resolve
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('/invitees?')) return pendingPage
    return { data: { success: true, data: { ...summary, invitees_total: 21 } } }
  })
  renderCard()
  await userEvent.click(await screen.findByRole('button', { name: 'See more' }))
  const dialog = await screen.findByRole('dialog', { name: 'Invited users' })
  expect(within(dialog).getByText('Loading invited users…')).toBeVisible()
  expect(
    within(dialog).getByRole('button', { name: 'Previous page' })
  ).toBeDisabled()
  expect(
    within(dialog).getByRole('button', { name: 'Next page' })
  ).toBeDisabled()
  await act(async () => {
    resolvePage(response)
  })
  expect(await within(dialog).findByText('loaded-person')).toBeVisible()
  expect(
    within(dialog).getByRole('button', { name: 'Next page' })
  ).toBeEnabled()
})

test('a failed next page never presents the previous names as current and can retry that page', async () => {
  let fail = true
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('/invitees?')) {
      const second = String(url).includes('p=2&')
      if (second && fail) throw new Error('offline')
      return {
        data: {
          success: true,
          data: {
            items: second ? ['retried-person'] : ['first-page-person'],
            total: 21,
            page: second ? 2 : 1,
            page_size: 20,
          },
        },
      }
    }
    return { data: { success: true, data: { ...summary, invitees_total: 21 } } }
  })
  renderCard()
  await userEvent.click(await screen.findByRole('button', { name: 'See more' }))
  const dialog = await screen.findByRole('dialog', { name: 'Invited users' })
  await within(dialog).findByText('first-page-person')
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Next page' })
  )
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(
    'Invited users could not be loaded.'
  )
  expect(
    within(dialog).queryByText('first-page-person')
  ).not.toBeInTheDocument()
  expect(
    within(dialog).getByRole('button', { name: 'Previous page' })
  ).toBeEnabled()
  fail = false
  await userEvent.click(within(dialog).getByRole('button', { name: 'Retry' }))
  expect(await within(dialog).findByText('retried-person')).toBeVisible()
  expect(get).toHaveBeenLastCalledWith(
    '/api/user/self/referrals/invitees?p=2&page_size=20'
  )
})

test('a page emptied after the preview was fetched has an explicit empty state', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('/invitees?')) {
      return {
        data: {
          success: true,
          data: { items: [], total: 0, page: 1, page_size: 20 },
        },
      }
    }
    return { data: { success: true, data: { ...summary, invitees_total: 21 } } }
  })
  renderCard()
  await userEvent.click(await screen.findByRole('button', { name: 'See more' }))
  const dialog = await screen.findByRole('dialog', { name: 'Invited users' })
  expect(
    await within(dialog).findByText('No invited users on this page.')
  ).toBeVisible()
  expect(within(dialog).queryByRole('listitem')).not.toBeInTheDocument()
  expect(
    within(dialog).getByRole('button', { name: 'Next page' })
  ).toBeDisabled()
})

test('switching accounts closes the old list and never reuses its cached names', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('/invitees?')) {
      return {
        data: {
          success: true,
          data: {
            items: ['old-private-person'],
            total: 21,
            page: 1,
            page_size: 20,
          },
        },
      }
    }
    return { data: { success: true, data: { ...summary, invitees_total: 21 } } }
  })
  const view = renderCard()
  await userEvent.click(await screen.findByRole('button', { name: 'See more' }))
  expect(await screen.findByText('old-private-person')).toBeVisible()
  get.mockResolvedValue({
    data: {
      success: true,
      data: {
        ...summary,
        inviter_username: 'new-inviter',
        invitees_preview: ['new-person'],
        invitees_total: 1,
      },
    },
  })
  view.rerender(
    <AffiliateRewardsCard
      user={{ ...owner, id: 2 }}
      affiliateLink='https://example.test/register?aff=new'
      onTransfer={vi.fn()}
    />
  )
  expect(await screen.findByText('new-inviter')).toBeVisible()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(screen.queryByText('old-private-person')).not.toBeInTheDocument()
  expect(screen.getByLabelText('Invited users')).toHaveTextContent('new-person')
  expect(screen.queryByText('invited-me')).not.toBeInTheDocument()
})
