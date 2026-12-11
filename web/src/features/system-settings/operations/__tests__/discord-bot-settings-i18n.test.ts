import { expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

const locales = { en, fr, ja, ru, tr, vi, zh, 'zh-TW': zhTW }
const keys = [
  'Chat Channel ID',
  'Channel where normal messages receive AI chat replies',
  'Image Channel ID',
  'Channel where image commands are accepted',
  'Video Channel ID',
  'Channel where video commands are accepted',
  'Discord Video Model',
  'Video model used by the Discord video command',
  'Enable Discord Video Generation',
  'Allow the Discord video command to submit video generation tasks.',
] as const

it.each(Object.entries(locales))(
  'translates Discord video settings for %s without an English fallback',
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
