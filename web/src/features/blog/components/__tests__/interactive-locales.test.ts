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
  'provides interactive blog instructions in %s',
  (language, resource) => {
    const translations: Record<string, unknown> = resource.translation
    for (const key of [
      'Interactive example',
      'Interactive blog content',
      'Interactive examples require a browser with credentialless frame support.',
      'Wrap self-contained HTML, CSS, and JavaScript examples (up to 256 KiB) in an interactive-html tag inside any localized Markdown content field. Examples render directly in an isolated, credentialless frame; Markdown code fences are also accepted.',
      'Examples cannot read the main site cookies, storage, or API keys. Fetches, external resources, forms, popups, and nested frames are blocked. Frame navigation remains sandboxed and credentialless. No authenticated API bridge is provided. Never publish secrets. Browser credentialless support is required; this is not a CPU or memory sandbox.',
      'When the example does not set a background color (or sets it to transparent), the frame stays transparent and shows the site background. Set an explicit background in your own CSS if the example needs one.',
      'Heredoc blocks',
      'Wrap a complete example in the PHP-style heredoc form (<<<EOF ... EOF;) when its content contains fences or tags that must stay literal. The same form also works directly as <<<interactive-html ... EOF;.',
      'Online examples',
      'Add one external HTTPS origin with the url attribute to allow fetch, forms and iframes. Inline scripts can read all input. Never publish API keys or secrets in an example.',
      'Client and server modes',
      'Client mode loads the example and its requests straight from the reader’s browser, so the target must allow CORS and framing.',
      'Server mode sends requests for the block’s single HTTPS origin through this site’s server instead: fetch() calls and iframe sources are forwarded without cookies, with public-URL SSRF checks, a 15-second timeout and 256 KiB limits. Use it when the target blocks browser requests with CORS or frame rules.',
      'Add client or server to a fence, heredoc or tag (for example <interactive-html url="https://api.example.org" mode="server">) to choose the delivery mode for that block.',
    ]) {
      expect(translations[key], key).toBeTruthy()
      if (language !== 'en') expect(translations[key], key).not.toBe(key)
    }
  }
)
