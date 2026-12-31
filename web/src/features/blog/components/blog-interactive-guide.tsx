import { useTranslation } from 'react-i18next'

import { HighlightedCode } from '@/components/ui/highlighted-code'

const OFFLINE_EXAMPLE = `<interactive-html>
<button onclick="this.textContent = Number(this.textContent) + 1">0</button>
<style>button { padding: 1rem; }</style>
</interactive-html>`

const HEREDOC_EXAMPLE = `<<<EOF
<interactive-html>
<button onclick="this.textContent = 'Done'">Try me</button>
</interactive-html>
EOF;`

const ONLINE_EXAMPLE = `<interactive-html url="https://docs.example.org">
<form target="demo" action="https://docs.example.org/search">
<input name="q"><button>→</button></form>
<iframe name="demo" title="Demo"></iframe>
</interactive-html>`

const SERVER_EXAMPLE = `<interactive-html url="https://api.example.org" mode="server">
<button onclick="fetch('/v1/echo').then(r => r.text()).then(t => document.getElementById('out').textContent = t)">Send</button>
<pre id="out"></pre>
</interactive-html>`

const SERVER_HEREDOC_EXAMPLE = `<<<interactive-html https://api.example.org server
<button onclick="fetch('/v1/echo')">Send</button>
EOF;`

export function BlogInteractiveGuide() {
  const { t } = useTranslation()
  return (
    <section
      className='min-w-0 space-y-2 rounded-lg border p-3 text-xs'
      aria-label={t('Interactive blog content')}
    >
      <h4 className='font-semibold'>{t('Interactive blog content')}</h4>
      <p className='text-muted-foreground'>
        {t(
          'Wrap self-contained HTML, CSS, and JavaScript examples (up to 256 KiB) in an interactive-html tag inside any localized Markdown content field. Examples render directly in an isolated, credentialless frame; Markdown code fences are also accepted.'
        )}
      </p>
      <HighlightedCode code={OFFLINE_EXAMPLE} language='xml' />
      <p className='text-muted-foreground'>
        {t(
          'Examples cannot read the main site cookies, storage, or API keys. Fetches, external resources, forms, popups, and nested frames are blocked. Frame navigation remains sandboxed and credentialless. No authenticated API bridge is provided. Never publish secrets. Browser credentialless support is required; this is not a CPU or memory sandbox.'
        )}
      </p>
      <p className='text-muted-foreground'>
        {t(
          'When the example does not set a background color (or sets it to transparent), the frame stays transparent and shows the site background. Set an explicit background in your own CSS if the example needs one.'
        )}
      </p>
      <h5 className='font-semibold'>{t('Heredoc blocks')}</h5>
      <p>
        {t(
          'Wrap a complete example in the PHP-style heredoc form (<<<EOF ... EOF;) when its content contains fences or tags that must stay literal. The same form also works directly as <<<interactive-html ... EOF;.'
        )}
      </p>
      <HighlightedCode code={HEREDOC_EXAMPLE} language='xml' />
      <h5 className='font-semibold'>{t('Online examples')}</h5>
      <p>
        {t(
          'Add one external HTTPS origin with the url attribute to allow fetch, forms and iframes. Inline scripts can read all input. Never publish API keys or secrets in an example.'
        )}
      </p>
      <HighlightedCode code={ONLINE_EXAMPLE} language='xml' />
      <h5 className='font-semibold'>{t('Client and server modes')}</h5>
      <p>
        {t(
          'Client mode loads the example and its requests straight from the reader’s browser, so the target must allow CORS and framing.'
        )}
      </p>
      <p>
        {t(
          'Server mode requires a published post and a short-lived reader grant for one HTTPS origin. Fetch and iframe requests use the server without site cookies, with public-URL checks, 25–30 second timeouts, 256 KiB request and 1–2 MiB response limits. GET, HEAD and POST are allowed by default; use methods="GET,HEAD" to narrow them. Other iframe origins, redirects and forms are blocked. A target’s framing refusal is never bypassed; use its official embed URL or open the original site. Permitted page assets may still load directly from the target.'
        )}
      </p>
      <p>
        {t(
          'Add client or server to a fence, heredoc or tag (for example <interactive-html url="https://api.example.org" mode="server">) to choose the delivery mode for that block.'
        )}
      </p>
      <HighlightedCode code={SERVER_EXAMPLE} language='xml' />
      <HighlightedCode code={SERVER_HEREDOC_EXAMPLE} language='xml' />
    </section>
  )
}
