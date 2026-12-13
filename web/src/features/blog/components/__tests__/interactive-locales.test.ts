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
  'provides reader consent and API tester instructions in %s',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of [
      'API tester',
      'Open API tester',
      'Run online example',
      'Leave empty for GET or enter JSON for POST (256 KiB max).',
      'Author scripts can read your input and use external forms, frames and requests. Do not enter secrets. Destination:',
      'Send shares your input and optional Bearer key with this endpoint. Verify it first. Never enter a site key.',
      'Add one external HTTPS origin to enable fetch, forms and iframes after consent. Inline scripts can read all input. Use the separate API tester for keys.',
      'Use an external HTTPS URL without a query. The tester accepts JSON, not author code. Requests require CORS support for Origin: null and any requested headers. No proxy or site credentials.',
    ]) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
