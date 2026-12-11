import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

// Policy precedes all author content and cannot be weakened by later meta tags.
// No same-origin, forms, popups, downloads, parent messaging bridge or API keys.
const INTERACTIVE_CSP =
  "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; connect-src 'none'; frame-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"

export function BlogInteractiveExample(props: { html: string }) {
  const { t } = useTranslation()
  const [runningHtml, setRunningHtml] = useState<string | null>(null)
  const running = runningHtml === props.html
  const supported =
    typeof HTMLIFrameElement !== 'undefined' &&
    'credentialless' in HTMLIFrameElement.prototype
  const document = `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${INTERACTIVE_CSP}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1"></head><body>${props.html}</body></html>`

  return (
    <section
      className='my-4 space-y-3 rounded-lg border p-3'
      aria-label={t('Interactive example')}
    >
      <p className='text-muted-foreground text-xs'>
        {t(
          'Interactive examples run in a credentialless, isolated frame without site data. Fetches and external resources are blocked; CORS is not bypassed.'
        )}
      </p>
      {!supported && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Interactive examples require a browser with credentialless frame support.'
          )}
        </p>
      )}
      <Button
        type='button'
        size='sm'
        variant='outline'
        disabled={!supported}
        onClick={() => setRunningHtml(running ? null : props.html)}
        aria-expanded={running}
      >
        {running ? t('Stop interactive example') : t('Run interactive example')}
      </Button>
      {supported && running && (
        <iframe
          title={t('Interactive example')}
          sandbox='allow-scripts'
          referrerPolicy='no-referrer'
          {...{ credentialless: '' }}
          allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; payment 'none'; usb 'none'; fullscreen 'none'"
          srcDoc={document}
          className='h-96 w-full rounded-md border bg-white'
        />
      )}
    </section>
  )
}
