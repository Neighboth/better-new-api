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
      'Model Access',
      'Discord Server Required',
      'Enable Discord Bot and Discord Login to verify membership. Restricted models stay blocked until verification is available.',
      'Require Discord membership for selected models or IDs matching the regex (RE2) in the API, Playground and Studio. Clear both fields to remove the requirement.',
      'Discord membership verification is unavailable. Please try again later.',
      'Prompt character limit',
      'Aspect ratio',
      'Aspect ratios',
      'When ratio is',
      'Default ratio',
      'Offer only ratios',
      '{{count}} / {{max}} characters',
      'Image reference cost',
      'Audio reference cost',
      'Video reference cost',
      'Minimum image references',
      'Minimum audio references',
      'Minimum video references',
      'Each reference consumes this many shared budget units. Default: 1.',
      '0 = keep the model cost',
      '0 = any reference count',
      'Shared reference budget',
      'The combined limit is measured in reference cost units.',
      'Reference file limits',
      'Image file limit (MiB)',
      'Audio file limit (MiB)',
      'Video file limit (MiB)',
      'Applies to uploads, source media, frames and fetched URLs. Default: 8 MiB; maximum: 256 MiB. Format values override the media limit.',
      'Reference file exceeds the model limit ({{limit}} MiB).',
      'Reference files exceed the model format limits ({{count}} skipped).',
    ]) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
