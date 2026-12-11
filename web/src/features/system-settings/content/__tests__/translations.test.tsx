import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { AnnouncementsSection } from '../announcements-section'
import { ApiInfoSection } from '../api-info-section'
import { FAQSection } from '../faq-section'

vi.mock('@/lib/api', () => ({ api: { put: vi.fn() } }))
const clients: QueryClient[] = []
beforeEach(() => {
  vi.mocked(api.put).mockResolvedValue({ data: { success: true } })
})
afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  vi.resetAllMocks()
})

test.each([
  {
    key: 'faq',
    Component: FAQSection,
    item: {
      id: 1,
      question: 'Default question',
      answer: 'Default answer',
      translations: { fr: { question: 'Question française' } },
    },
    field: 'Question',
    translatedField: 'question',
  },
  {
    key: 'api_info',
    Component: ApiInfoSection,
    item: {
      id: 1,
      url: 'https://api.example/v1',
      route: 'Default route',
      description: 'Default description',
      color: 'blue',
      translations: { fr: { route: 'Route française' } },
    },
    field: 'Route Description',
    translatedField: 'route',
  },
  {
    key: 'announcements',
    Component: AnnouncementsSection,
    item: {
      id: 1,
      content: 'Default announcement',
      extra: 'Default detail',
      publishDate: '2026-12-10T00:00:00Z',
      type: 'default',
      translations: { fr: { content: 'Annonce française' } },
    },
    field: 'Content',
    translatedField: 'content',
  },
])(
  '$key saves a translated field without changing the original or other languages',
  async ({ key, Component, item, field, translatedField }) => {
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    clients.push(client)
    render(
      <QueryClientProvider client={client}>
        <Component enabled data={JSON.stringify([item])} />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Editing language' }),
      'tr'
    )
    await user.type(
      screen.getByRole('textbox', { name: `${field} (Translation)` }),
      'Türkçe metin'
    )
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await user.click(screen.getByRole('button', { name: 'Save Settings' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/option/', {
        key: `console_setting.${key}`,
        value: JSON.stringify([
          {
            ...item,
            translations: {
              ...item.translations,
              tr: { [translatedField]: 'Türkçe metin' },
            },
          },
        ]),
      })
    )
  }
)
