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
      'Heredoc blocks',
      'Online examples',
      'Requests are sent by the server (no CORS requirement).',
      'Requests are sent from the browser (the endpoint must allow CORS).',
      'When the example does not set a background color (or sets it to transparent), the frame stays transparent and shows the site background. Set an explicit background in your own CSS if the example needs one.',
      'Wrap a complete example in the PHP-style heredoc form (<<<EOF ... EOF;) when its content contains fences or tags that must stay literal. The same form also works directly as <<<interactive-html ... EOF; or <<<api-tester ... EOF;.',
      'Add the client option to a fence or tag (for example <api-tester endpoint="https://api.example.org/v1/echo" client>) to send that block’s requests from the reader’s browser instead. Client requests require the target to allow CORS for Origin: null and the requested headers.',
    ]) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
