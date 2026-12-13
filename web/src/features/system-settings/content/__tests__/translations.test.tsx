import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import tr from '@/i18n/locales/tr.json'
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

const panels = [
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
]

test.each(panels)(
  '$key can retry a rejected translation without losing the original or other languages',
  async ({ key, Component, item, field, translatedField }) => {
    vi.mocked(api.put).mockResolvedValueOnce({ data: { success: false } })
    const client = new QueryClient({
      defaultOptions: { mutations: { retry: false } },
    })
    clients.push(client)
    client.setQueryData(['status'], {})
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
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
    expect(client.getQueryState(['status'])?.isInvalidated).toBe(false)
    const retry = await screen.findByRole('button', { name: 'Save Settings' })
    expect(retry).toBeEnabled()
    await user.click(retry)
    await waitFor(() =>
      expect(client.getQueryState(['status'])?.isInvalidated).toBe(true)
    )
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

test.each(panels)(
  '$key visibility stays unchanged on rejection and refreshes the dashboard on save',
  async ({ key, Component }) => {
    vi.mocked(api.put).mockResolvedValueOnce({ data: { success: false } })
    const client = new QueryClient()
    clients.push(client)
    client.setQueryData(['status'], {})
    render(
      <QueryClientProvider client={client}>
        <Component enabled data='[]' />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    const toggle = screen.getByRole('switch', { name: 'Enabled' })
    toggle.focus()
    await user.keyboard(' ')
    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
    expect(toggle).toBeChecked()
    expect(client.getQueryState(['status'])?.isInvalidated).toBe(false)
    await user.click(toggle)
    await waitFor(() =>
      expect(client.getQueryState(['status'])?.isInvalidated).toBe(true)
    )
    await waitFor(() => expect(toggle).not.toBeChecked())
    expect(api.put).toHaveBeenLastCalledWith('/api/option/', {
      key: `console_setting.${key}_enabled`,
      value: false,
    })
  }
)

test('API badge color follows the interface language while keeping its stored value', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: 'en', resources: { en, tr } })
  const client = new QueryClient()
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <ApiInfoSection enabled data={JSON.stringify([panels[1].item])} />
      </I18nextProvider>
    </QueryClientProvider>
  )
  await userEvent.setup().click(screen.getByRole('button', { name: 'Edit' }))
  expect(screen.getByText('Blue')).toBeInTheDocument()
  await act(async () => {
    await i18n.changeLanguage('tr')
  })
  expect(screen.queryByText('Mavi')).toBeInTheDocument()
})

test.each(panels)(
  '$key prevents overlapping row edits while a translation is being saved',
  async ({ Component, item, field }) => {
    let finish!: () => void
    vi.mocked(api.put).mockReturnValueOnce(
      new Promise((resolve) => {
        finish = () => resolve({ data: { success: true } })
      })
    )
    const client = new QueryClient()
    clients.push(client)
    render(
      <QueryClientProvider client={client}>
        <Component enabled data={JSON.stringify([item])} />
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.type(
      screen.getByRole('textbox', { name: `${field} (Translation)` }),
      'Updated'
    )
    await user.click(screen.getByRole('button', { name: 'Update' }))
    await user.click(screen.getByRole('button', { name: 'Save Settings' }))
    const saving = await screen.findByRole('button', { name: 'Saving...' })
    try {
      expect(saving).toBeDisabled()
      expect(screen.getByRole('switch')).toHaveAttribute(
        'aria-disabled',
        'true'
      )
      expect(screen.getByRole('button', { name: 'Edit' })).toBeDisabled()
      expect(screen.getByRole('button', { name: /^Add / })).toBeDisabled()
    } finally {
      await act(async () => finish())
    }
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Edit' })).toBeEnabled()
    )
  }
)

test('admin previews follow the interface language and use fallback per field', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: 'en', resources: { en, tr } })
  const client = new QueryClient()
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <FAQSection
          enabled
          data={JSON.stringify([
            {
              question: 'Original question',
              answer: 'Original answer',
              translations: { tr: { question: 'Türkçe soru' } },
            },
          ])}
        />
        <ApiInfoSection
          enabled
          data={JSON.stringify([
            {
              url: 'https://api.example/v1',
              route: 'Route',
              description: 'Original info',
              color: 'blue',
              translations: {
                en: { route: 'English label' },
                tr: { description: 'Türkçe bilgi' },
              },
            },
          ])}
        />
        <AnnouncementsSection
          enabled
          data={JSON.stringify([
            {
              content: 'Original news',
              publishDate: new Date().toISOString(),
              type: 'ongoing',
              translations: {
                tr: { content: 'Türkçe haber', extra: 'Türkçe ayrıntı' },
              },
            },
          ])}
        />
      </I18nextProvider>
    </QueryClientProvider>
  )
  expect(await screen.findByText('Original news')).toBeInTheDocument()
  await act(async () => {
    await i18n.changeLanguage('tr')
  })
  for (const label of [
    'Türkçe soru',
    'Original answer',
    'English label',
    'Türkçe bilgi',
    'https://api.example/v1',
    'Türkçe haber',
    'Türkçe ayrıntı',
    tr.translation['Just now'],
    tr.translation['In progress'],
  ]) {
    expect(screen.queryByText(label), label).toBeInTheDocument()
  }
})

test('adding a translation to a legacy announcement preserves its hash-based read identity', async () => {
  const client = new QueryClient()
  clients.push(client)
  const original = {
    content: 'Legacy news',
    publishDate: '2026-11-03T10:00:00Z',
  }
  render(
    <QueryClientProvider client={client}>
      <AnnouncementsSection enabled data={JSON.stringify([original])} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  const select = screen.getByRole('combobox', { name: 'Editing language' })
  const translations: Record<string, { content: string }> = {}
  for (const [locale, content] of Object.entries({
    en: 'News',
    tr: 'Haber',
    fr: 'Info',
    ja: '新着',
    ru: 'Новости',
    vi: 'Tin',
    zh: '公告',
    'zh-TW': '訊息',
  })) {
    await user.selectOptions(select, locale)
    await user.type(
      screen.getByRole('textbox', { name: 'Content (Translation)' }),
      content
    )
    translations[locale] = { content }
  }
  await user.click(screen.getByRole('button', { name: 'Update' }))
  const save = await screen.findByRole('button', { name: 'Save Settings' })
  expect(save).toBeEnabled()
  await user.click(save)
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  const payload = vi.mocked(api.put).mock.calls[0][1] as { value: string }
  const [saved] = JSON.parse(payload.value)
  expect(saved).toMatchObject({ ...original, translations })
  expect(saved.id).toBeUndefined()
  expect(saved.type).toBeUndefined()
})
