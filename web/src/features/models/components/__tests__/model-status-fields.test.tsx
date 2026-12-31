import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { ModelStatusFields } from '../drawers/model-status-fields'

vi.mock('@/lib/api', () => ({
  api: { get: vi.fn() },
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

function StatefulFields(props: {
  initialProvider?: string
  initialComponent?: string
  onProviderChange?: (value: string) => void
  onComponentChange?: (value: string) => void
}) {
  const [provider, setProvider] = useState(props.initialProvider ?? '')
  const [component, setComponent] = useState(props.initialComponent ?? '')
  return (
    <ModelStatusFields
      provider={provider}
      component={component}
      onProviderChange={(value) => {
        setProvider(value)
        props.onProviderChange?.(value)
      }}
      onComponentChange={(value) => {
        setComponent(value)
        props.onComponentChange?.(value)
      }}
    />
  )
}

test('status selectors use catalog providers and published component IDs without URL input', async () => {
  const onProviderChange = vi.fn()
  const onComponentChange = vi.fn()
  vi.mocked(api.get).mockImplementation(async (url, config) => {
    if (url === '/api/model/status/providers') {
      return {
        data: {
          success: true,
          data: [
            {
              id: 'deepseek',
              name: 'DeepSeek Status',
              kind: 'flashduty',
              base_url: 'https://status.deepseek.com',
            },
            {
              id: 'claude',
              name: 'Claude Status',
              kind: 'statuspage',
              base_url: 'https://status.claude.com',
            },
          ],
        },
      }
    }
    if (url === '/api/model/status/components') {
      expect(config?.params).toEqual({ provider: 'deepseek' })
      return {
        data: {
          success: true,
          data: [
            { id: 'v4-pro', name: 'DeepSeek V4 Pro API' },
            { id: 'v4-flash', name: 'DeepSeek V4.1 Flash API' },
          ],
        },
      }
    }
    throw new Error(`unexpected ${url}`)
  })

  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <QueryClientProvider client={client}>
      <StatefulFields
        onProviderChange={onProviderChange}
        onComponentChange={onComponentChange}
      />
    </QueryClientProvider>
  )

  const providerSelect = screen.getByRole('combobox', {
    name: /Official status provider/,
  })
  expect(providerSelect).toBeVisible()
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  expect(
    await screen.findByRole('option', { name: 'DeepSeek Status' })
  ).toHaveValue('deepseek')

  await userEvent.selectOptions(providerSelect, 'deepseek')
  expect(onProviderChange).toHaveBeenCalledWith('deepseek')

  const componentSelect = await screen.findByRole('combobox', {
    name: /Published component/,
  })
  await waitFor(() => expect(componentSelect).not.toBeDisabled())
  expect(
    screen.getByRole('option', { name: 'DeepSeek V4 Pro API' })
  ).toHaveValue('v4-pro')
  expect(
    screen.getByRole('option', { name: 'DeepSeek V4.1 Flash API' })
  ).toHaveValue('v4-flash')

  await userEvent.selectOptions(componentSelect, 'v4-flash')
  expect(onComponentChange).toHaveBeenCalledWith('v4-flash')
})
