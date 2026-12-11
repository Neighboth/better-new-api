import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, test } from 'vitest'

import en from '@/i18n/locales/en.json'
import tr from '@/i18n/locales/tr.json'

import { AnnouncementsPanel } from '../announcements-panel'
import { ApiInfoItemComponent } from '../api-info-item'
import { FAQPanel } from '../faq-panel'

const originalAnimations = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'getAnimations'
)
beforeEach(() => {
  Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
})
afterEach(() => {
  cleanup()
  if (originalAnimations) {
    Object.defineProperty(
      HTMLElement.prototype,
      'getAnimations',
      originalAnimations
    )
  } else {
    Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
  }
})

test('FAQ, API labels and announcement timeline/detail follow a language switch without changing URLs', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: 'en', resources: { en, tr } })
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  const apiItem = {
    url: 'https://api.example/v1',
    route: 'Legacy route',
    description: 'Legacy description',
    color: 'blue',
    translations: {
      en: { route: 'English route', description: 'English description' },
      tr: { route: 'Türkçe bağlantı', description: 'Türkçe açıklama' },
    },
  }
  client.setQueryData(['status'], {
    faq: [
      {
        id: 1,
        question: 'Legacy question',
        answer: 'Legacy answer',
        translations: {
          en: { question: 'English question', answer: 'English answer' },
          tr: { question: 'Türkçe soru', answer: 'Türkçe yanıt' },
        },
      },
    ],
    announcements: [
      {
        id: 1,
        content: 'Legacy announcement',
        extra: 'Legacy detail',
        translations: {
          en: { content: 'English announcement', extra: 'English detail' },
          tr: { content: 'Türkçe duyuru', extra: 'Türkçe ayrıntı' },
        },
      },
    ],
  })
  try {
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <FAQPanel />
          <ApiInfoItemComponent
            item={apiItem}
            status={{ latency: null, testing: false, error: false }}
            onTest={() => {}}
          />
          <AnnouncementsPanel />
        </I18nextProvider>
      </QueryClientProvider>
    )
    const user = userEvent.setup()
    expect(screen.getByText('English route')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'English question' }))
    expect(screen.getByText('English answer')).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: /English announcement/ })
    )
    expect(screen.getByText('English detail')).toBeInTheDocument()
    await act(async () => {
      await i18n.changeLanguage('tr')
    })
    expect(screen.getByText('Türkçe soru')).toBeInTheDocument()
    expect(screen.getByText('Türkçe yanıt')).toBeInTheDocument()
    expect(screen.getByText('Türkçe bağlantı')).toBeInTheDocument()
    expect(screen.getByText('Türkçe açıklama')).toBeInTheDocument()
    expect(screen.getByText('Türkçe ayrıntı')).toBeInTheDocument()
    expect(screen.getByText('https://api.example/v1')).toBeInTheDocument()
  } finally {
    client.clear()
  }
})
