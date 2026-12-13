import { expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

it.each(Object.entries({ en, fr, ja, ru, tr, vi, zh, 'zh-TW': zhTW }))(
  'translates model prompt and aspect ratio controls for %s',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of [
      'Prompt character limit',
      'Aspect ratio',
      'Aspect ratios',
      'When ratio is',
      'Default ratio',
      'Offer only ratios',
      '{{count}} / {{max}} characters',
    ]) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
