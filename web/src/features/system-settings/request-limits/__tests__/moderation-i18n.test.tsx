import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import viLocale from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { SensitiveWordsSection } from '../sensitive-words-section'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn() } }))

const locales = { en, fr, ja, ru, tr, vi: viLocale, zh, 'zh-TW': zhTW }
const keys = [
  'Moderation',
  'Save moderation',
  'Sensitive keyword filter',
  'Blocks matching keywords before any request is sent upstream. Independent of model-based moderation.',
  'Blocked keywords',
  'Enter one keyword per line',
  'Each line represents one keyword. Matching prompts are blocked before any request is sent upstream.',
  'Model-based moderation',
  'Checks prompts alongside generation. Flagged requests are stopped. Streaming output may arrive before the verdict and cannot be recalled; non-streaming output waits for the verdict.',
  'Moderation models',
  'Select moderation models in priority order...',
  'Choose site models in priority order. On errors, the next model is tried; flagged prompts stop the request.',
  'Exempt models',
  'Exempt user groups',
  'Exempt users',
  'Search and select users...',
  'Requests for these models skip keyword filtering and model-based moderation.',
  'Requests from these user groups skip keyword filtering and model-based moderation.',
  'Exemptions skip both sensitive keyword filtering and model-based moderation.',
  'Loading...',
  'No matching items',
  'Failed to load models',
  'Failed to load users',
  'Watermark Exemptions',
  'Skip watermarking for specific models, user groups, or users.',
  'Watermark-Free Models',
  'Watermark-Free User Groups',
  'Watermark-Free Users',
  'Select models exempt from watermarking...',
  'Select user groups exempt from watermarking...',
  'Users in these groups will receive clean videos without any watermark.',
  'Videos generated with these models will not include a watermark.',
  'These users will receive videos without a watermark.',
] as const

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it.each(Object.entries(locales))(
  'ships translated moderation and watermark exemption guidance for %s without English fallback',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of keys) {
      expect(translations[key], `${language}: ${key}`).toBeTruthy()
      if (language !== 'en') {
        expect(translations[key], `${language}: ${key}`).not.toBe(key)
      }
    }
  }
)

it('updates accessible labels and descriptions when the interface language changes', async () => {
  const i18n = createInstance()
  await i18n.use(initReactI18next).init({
    lng: 'en',
    fallbackLng: false,
    keySeparator: false,
    resources: { en, tr },
  })
  vi.mocked(api.get).mockResolvedValue({ data: { success: true, data: [] } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = (languageKey: string) => (
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <SensitiveWordsSection
          key={languageKey}
          defaultValues={{
            CheckSensitiveEnabled: true,
            ModerationEnabled: true,
          }}
        />
      </QueryClientProvider>
    </I18nextProvider>
  )
  const rendered = render(view('section'))
  expect(
    screen.getByRole('combobox', { name: 'Moderation models' })
  ).toBeVisible()
  await act(() => i18n.changeLanguage('tr'))
  rendered.rerender(view('section'))

  expect(
    screen.getByRole('combobox', { name: tr.translation['Moderation models'] })
  ).toHaveAccessibleDescription(
    tr.translation[
      'Choose site models in priority order. On errors, the next model is tried; flagged prompts stop the request.'
    ]
  )
  expect(
    screen.getByRole('switch', {
      name: tr.translation['Model-based moderation'],
    })
  ).toHaveAccessibleDescription(
    tr.translation[
      'Checks prompts alongside generation. Flagged requests are stopped. Streaming output may arrive before the verdict and cannot be recalled; non-streaming output waits for the verdict.'
    ]
  )
  rendered.unmount()
  client.clear()
})
