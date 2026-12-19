import { useTranslation } from 'react-i18next'

import { HighlightedCode } from '@/components/ui/highlighted-code'

const OFFLINE_EXAMPLE = `<interactive-html>
<button onclick="this.textContent = Number(this.textContent) + 1">0</button>
<style>button { padding: 1rem; }</style>
</interactive-html>`

const ONLINE_EXAMPLE = `<interactive-html url="https://docs.example.org">
<form target="demo" action="https://docs.example.org/search">
<input name="q"><button>→</button></form>
<iframe name="demo" title="Demo"></iframe>
</interactive-html>`

const TESTER_EXAMPLE = `<api-tester endpoint="https://api.example.org/v1/echo">
{"message":"Hello"}
</api-tester>`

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
      <h5 className='font-semibold'>{t('Online examples')}</h5>
      <p>
        {t(
          'Add one external HTTPS origin with the url attribute to allow fetch, forms and iframes. Inline scripts can read all input. Use the separate API tester for keys.'
        )}
      </p>
      <HighlightedCode code={ONLINE_EXAMPLE} language='xml' />
      <h5 className='font-semibold'>{t('API tester')}</h5>
      <p>
        {t(
          'Use an external HTTPS URL without a query in the endpoint attribute. The tester accepts JSON, not author code. Requests require CORS support for Origin: null and any requested headers. No proxy or site credentials.'
        )}
      </p>
      <p>{t('Leave empty for GET or enter JSON for POST (256 KiB max).')}</p>
      <HighlightedCode code={TESTER_EXAMPLE} language='xml' />
    </section>
  )
}
