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
    </section>
  )
}
