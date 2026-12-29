import { expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import tr from '@/i18n/locales/tr.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

import { COMBINED_MODEL_ERROR } from '../combined-models'

it.each(Object.entries({ en, fr, ja, ru, tr, vi, zh, 'zh-TW': zhTW }))(
  'translates combined model controls, routing details and validation in %s with intact placeholders',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of [
      'Combined models',
      'Publish one model ID with ordered variants. Only variants that fit the input plus requested output are tried; 0 means no variant limit. The channel context limit still applies.',
      'Each eligible variant tries distinct enabled keys before the next variant, then other channels for this ID, then relay fallback. Billing and API key model access use the combined ID; personal blocks, membership rules and quotas also apply to variants.',
      'No combined models configured.',
      'Combined model {{index}}',
      'Combined model ID',
      'Remove combined model {{index}}',
      'Also publish variants as separate models',
      'Variant {{index}} model ID',
      'Variant {{index}} context limit',
      'Move variant {{index}} up',
      'Move variant {{index}} down',
      'Remove variant {{index}}',
      'Add variant',
      'Add combined model',
      COMBINED_MODEL_ERROR,
    ]) {
      expect(translations[key], key).toBeTypeOf('string')
      expect(translations[key], key).not.toBe('')
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
      const value = translations[key]
      if (typeof value !== 'string') {
        throw new Error(`Invalid translation: ${key}`)
      }
      expect(value.match(/{{\w+}}/g) ?? [], key).toEqual(
        key.match(/{{\w+}}/g) ?? []
      )
    }
  }
)
