import i18next from 'i18next'
import { describe, expect, test } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

import { getLocalizedServerErrorMessage } from '../server-error-message'

describe('public authentication errors', () => {
  test('store failure uses the safe unavailable translation instead of server detail', () => {
    expect(
      getLocalizedServerErrorMessage(
        {
          code: 'PUBLIC_AUTH_UNAVAILABLE',
          message: 'internal Redis path',
        },
        (key) => `translated:${key}`
      )
    ).toBe(
      'translated:Service temporarily unavailable. Please try again later.'
    )
  })

  test('rate limit preserves remaining wait time and translates in all supported locales', async () => {
    const resources = { en, tr, zh, 'zh-TW': zhTW, fr, ru, ja, vi }
    const key = 'Rate limit exceeded. Please try again in {{duration}}.'
    for (const [language, resource] of Object.entries(resources)) {
      const instance = i18next.createInstance()
      await instance.init({
        lng: language,
        fallbackLng: false,
        resources: { [language]: resource },
      })
      const message = getLocalizedServerErrorMessage(
        {
          response: {
            status: 429,
            headers: { 'retry-after': '65' },
            data: { code: 'PUBLIC_AUTH_LIMIT', message: 'raw server text' },
          },
        },
        (source, options) => instance.t(source, options)
      )
      expect(instance.exists(key)).toBe(true)
      expect(message).toBe(
        instance.t(key, {
          duration: `1 ${instance.t('minutes')} 5 ${instance.t('seconds')}`,
        })
      )
    }
  })
})
