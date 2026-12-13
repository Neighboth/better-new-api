import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, test } from 'vitest'

import { ModelTagsPanel } from '../model-tags-panel'

afterEach(cleanup)

test('partially translated suffixes remain visible and update when the UI language changes', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'ja', fallbackLng: false, resources: {} })
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  client.setQueryData(['status'], {
    model_tags_box_enabled: true,
    model_tags_config: JSON.stringify({
      builtin_descriptions: { ':floor': 'Original floor', ':nitro': 42 },
      builtin_descriptions_i18n: {
        ':floor': { ja: ' ', en: 'English floor', tr: 'Türkçe taban' },
        ':nitro': { tr: 'Hızlı yanıt' },
      },
      custom_tags: [
        {
          tag: 'legacy',
          description: 'Original tag',
          descriptions_i18n: { en: '  ', tr: 'Eski etiket' },
        },
        {
          id: 'custom',
          tag: ':custom',
          descriptions_i18n: {
            tr: 'Türkçe açıklama',
            fr: 'Description française',
          },
        },
      ],
    }),
  })
  try {
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <ModelTagsPanel />
        </I18nextProvider>
      </QueryClientProvider>
    )
    // No Japanese/English/legacy description: use the stable available-locale fallback.
    expect(screen.getByText('Description française')).toBeInTheDocument()
    expect(screen.getByText('English floor')).toBeInTheDocument()
    expect(screen.getByText('Hızlı yanıt')).toBeInTheDocument()
    expect(screen.getByText('Original tag')).toBeInTheDocument()
    await act(async () => {
      await i18n.changeLanguage('tr')
    })
    expect(screen.getByText('Türkçe açıklama')).toBeInTheDocument()
    expect(screen.getByText('Türkçe taban')).toBeInTheDocument()
    expect(screen.getByText('Eski etiket')).toBeInTheDocument()
    expect(screen.getByText(':custom')).toBeInTheDocument()
  } finally {
    client.clear()
  }
})
