import { expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

const keys = [
  'Sandbox upload bandwidth',
  'Sandbox download bandwidth',
  'Upload bandwidth unit',
  'Download bandwidth unit',
  'Bandwidth must be a whole number between 1 KiB/s and 1 GiB/s.',
  'Per execution, shared by all sandbox connections. Upload sends data; download receives data. Maximum burst: 32 KiB.',
] as const

it.each(Object.entries({ en, fr, ja, ru, tr, vi, zh, 'zh-TW': zhTW }))(
  'translates sandbox bandwidth controls and validation for %s',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of keys) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
