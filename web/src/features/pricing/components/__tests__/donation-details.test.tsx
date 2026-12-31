import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { ModelDetailsContent } from '../model-details'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))
vi.mock('@visactor/react-vchart', () => ({ VChart: () => null }))
vi.mock('@visactor/vchart', () => ({
  ThemeManager: { setCurrentTheme: vi.fn() },
}))
vi.mock('@/lib/lobe-icon', () => ({ getLobeIcon: () => null }))
vi.mock('@/lib/api', () => ({
  api: { get: vi.fn() },
  getStatus: vi.fn().mockRejectedValue(new Error('offline')),
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

test('a guest can sign in from the donation invitation above the tabs and return to the selected model', async () => {
  vi.mocked(api.get).mockImplementation(async (path) => ({
    data: {
      success: true,
      data:
        path === '/api/payments/models/87'
          ? {
              model_id: 87,
              enabled: true,
              providers: [{ id: 'nowpayments', available: true }],
            }
          : null,
    },
  }))
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <ModelDetailsContent
        model={{
          id: 87,
          model_name: 'team/chat',
          quota_type: 0,
          model_ratio: 1,
          completion_ratio: 1,
          enable_groups: ['default'],
          artificial_analysis_disabled: true,
        }}
        groupRatio={{ default: 1 }}
        usableGroup={{ default: { ratio: 1, desc: 'Default' } }}
        endpointMap={{}}
        autoGroups={[]}
        priceRate={1}
        usdExchangeRate={1}
        tokenUnit='M'
      />
    </QueryClientProvider>
  )
  const donate = await screen.findByRole('button', { name: 'Donate' })
  expect(screen.getByText('Help us keep this model active')).toBeVisible()
  expect(
    donate.compareDocumentPosition(screen.getByRole('tablist')) &
      Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  fireEvent.click(donate)
  expect(navigate).toHaveBeenCalledWith({
    to: '/sign-in',
    search: { redirect: '/pricing/team%2Fchat' },
  })
})
