import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { useState } from 'react'
import { I18nextProvider } from 'react-i18next'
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
  const user = userEvent.setup()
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
  await user.click(providerSelect)
  await user.click(
    await screen.findByRole('option', { name: 'DeepSeek Status' })
  )
  expect(onProviderChange).toHaveBeenCalledWith('deepseek')
  expect(providerSelect).toHaveTextContent('DeepSeek Status')

  const componentSelect = await screen.findByRole('combobox', {
    name: /Published component/,
  })
  await waitFor(() => expect(componentSelect).not.toBeDisabled())
  await user.click(componentSelect)
  expect(
    await screen.findByRole('option', { name: 'DeepSeek V4 Pro API' })
  ).toBeVisible()
  await user.click(
    screen.getByRole('option', { name: 'DeepSeek V4.1 Flash API' })
  )
  expect(onComponentChange).toHaveBeenCalledWith('v4-flash')
  expect(componentSelect).toHaveTextContent('DeepSeek V4.1 Flash API')

  await user.click(componentSelect)
  await user.click(
    await screen.findByRole('option', { name: 'Select a component' })
  )
  expect(onComponentChange).toHaveBeenCalledWith('')
  expect(componentSelect).toHaveTextContent('Select a component')

  await user.click(providerSelect)
  await user.click(
    await screen.findByRole('option', { name: 'No official status' })
  )
  expect(onProviderChange).toHaveBeenCalledWith('')
  expect(providerSelect).toHaveTextContent('No official status')
  expect(componentSelect).toBeDisabled()
})

test('empty status selectors show translated labels instead of their internal sentinel', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: { success: true, data: [] },
  })
  const translations = createInstance()
  await translations.init({
    lng: 'tr',
    resources: {
      tr: {
        translation: {
          'Official status provider': 'Resmî durum sağlayıcısı',
          'No official status': 'Resmî durum yok',
          'Published component': 'Yayımlanan bileşen',
          'Select a component': 'Bir bileşen seçin',
        },
      },
    },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  render(
    <I18nextProvider i18n={translations}>
      <QueryClientProvider client={client}>
        <StatefulFields />
      </QueryClientProvider>
    </I18nextProvider>
  )

  expect(
    screen.getByRole('combobox', { name: 'Resmî durum sağlayıcısı' })
  ).toHaveTextContent('Resmî durum yok')
  expect(
    screen.getByRole('combobox', { name: 'Yayımlanan bileşen' })
  ).toHaveTextContent('Bir bileşen seçin')
  expect(screen.queryByText('__none')).not.toBeInTheDocument()
})
