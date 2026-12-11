import { act, cleanup, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, test } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

import { NotificationPopover } from '../notification-popover'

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

test('an open notification timeline translates content and relative time in all shipped languages', async () => {
  const resources = { en, tr, fr, ja, ru, vi, zh, 'zh-TW': zhTW }
  const translations = {
    en: { content: 'English announcement', extra: 'English detail' },
    tr: { content: 'Türkçe duyuru', extra: 'Türkçe ayrıntı' },
    fr: { content: 'Annonce française', extra: 'Détail français' },
    ja: { content: '日本語のお知らせ', extra: '日本語の詳細' },
    ru: { content: 'Русское объявление', extra: 'Подробности на русском' },
    vi: { content: 'Thông báo tiếng Việt', extra: 'Chi tiết tiếng Việt' },
    zh: { content: '简体中文公告', extra: '简体中文详情' },
    'zh-TW': { content: '繁體中文公告', extra: '繁體中文詳情' },
  }
  const i18n = createInstance()
  await i18n.init({ lng: 'en', fallbackLng: 'en', resources })
  render(
    <I18nextProvider i18n={i18n}>
      <NotificationPopover
        open
        onOpenChange={() => {}}
        unreadCount={0}
        activeTab='announcements'
        onTabChange={() => {}}
        notice=''
        loading={false}
        announcements={[
          {
            id: 1,
            content: 'Original announcement',
            extra: 'Original detail',
            publishDate: new Date().toISOString(),
            translations,
          },
        ]}
      />
    </I18nextProvider>
  )
  expect(await screen.findByText('English announcement')).toBeInTheDocument()
  for (const locale of Object.keys(resources) as (keyof typeof resources)[]) {
    await act(async () => {
      await i18n.changeLanguage(locale)
    })
    expect(screen.getByText(translations[locale].content)).toBeInTheDocument()
    expect(screen.getByText(translations[locale].extra)).toBeInTheDocument()
    expect(
      screen.getByText((text) =>
        text.startsWith(resources[locale].translation['Just now'])
      )
    ).toBeInTheDocument()
  }
})
