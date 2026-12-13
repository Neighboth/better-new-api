import { useTranslation } from 'react-i18next'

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
          'Use an interactive-html code fence in any localized Markdown content field for self-contained HTML, CSS, and JavaScript examples (up to 256 KiB). Readers choose when to run them.'
        )}
      </p>
      <pre className='bg-muted max-w-full overflow-x-auto rounded p-2 font-mono whitespace-pre'>
        {
          '```interactive-html\n<button onclick="this.textContent = Number(this.textContent) + 1">0</button>\n<style>button { padding: 1rem; }</style>\n```'
        }
      </pre>
      <p className='text-muted-foreground'>
        {t(
          'Examples cannot read the main site cookies, storage, or API keys. Fetches, external resources, forms, popups, and nested frames are blocked. Frame navigation remains sandboxed and credentialless. No CORS bypass or authenticated API bridge is provided. Never publish secrets. Browser credentialless support is required; this is not a CPU or memory sandbox.'
        )}
      </p>
      <h5 className='font-semibold'>{t('Run online example')}</h5>
      <p>
        {t(
          'Add one external HTTPS origin to enable fetch, forms and iframes after consent. Inline scripts can read all input. Use the separate API tester for keys.'
        )}
      </p>
      <pre className='bg-muted max-w-full overflow-x-auto rounded p-2 font-mono whitespace-pre'>
        {
          '```interactive-html https://docs.example.org\n<form target="demo" action="https://docs.example.org/search">\n<input name="q"><button>→</button></form>\n<iframe name="demo" title="Demo"></iframe>\n```'
        }
      </pre>
      <h5 className='font-semibold'>{t('API tester')}</h5>
      <p>
        {t(
          'Use an external HTTPS URL without a query. The tester accepts JSON, not author code. Requests require CORS support for Origin: null and any requested headers. No proxy or site credentials.'
        )}
      </p>
      <p>{t('Leave empty for GET or enter JSON for POST (256 KiB max).')}</p>
      <pre className='bg-muted max-w-full overflow-x-auto rounded p-2 font-mono whitespace-pre'>
        {
          '```api-tester https://api.example.org/v1/echo\n{"message":"Hello"}\n```'
        }
      </pre>
    </section>
  )
}
