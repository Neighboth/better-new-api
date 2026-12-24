import { useTranslation } from 'react-i18next'

import { apiTesterBody } from './api-tester-document'
import type { InteractiveMode } from './interactive-fence'

function siteConnectSource(): string {
  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  return /^https?:\/\/[a-z0-9.:-]+$/i.test(origin) ? origin : "'self'"
}

function connectSource(mode: InteractiveMode): string {
  if (mode.kind === 'offline') return "'none'"
  if (mode.kind === 'tester' && mode.requestMode === 'server') {
    return siteConnectSource()
  }
  return mode.url.origin
}

function exampleDocument(mode: InteractiveMode, body: string) {
  const connect = connectSource(mode)
  const embed = mode.kind === 'online' ? mode.url.origin : "'none'"
  const policy = `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; connect-src ${connect}; frame-src ${embed}; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action ${embed};`
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1"></head><body>${body}</body></html>`
}

export function BlogInteractiveExample(props: {
  html: string
  mode: InteractiveMode
}) {
  const { t } = useTranslation()
  const supported =
    typeof HTMLIFrameElement !== 'undefined' &&
    'credentialless' in HTMLIFrameElement.prototype
  const mode = props.mode
  const title =
    mode.kind === 'tester' ? t('API tester') : t('Interactive example')

  if (!supported) {
    return (
      <section
        className='text-muted-foreground my-4 rounded-lg border p-3 text-xs'
        aria-label={title}
      >
        {t(
          'Interactive examples require a browser with credentialless frame support.'
        )}
      </section>
    )
  }

  return (
    <section className='my-4' aria-label={title}>
      <iframe
        title={title}
        sandbox={
          mode.kind === 'online' ? 'allow-scripts allow-forms' : 'allow-scripts'
        }
        referrerPolicy='no-referrer'
        {...{ credentialless: '' }}
        allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; payment 'none'; usb 'none'; fullscreen 'none'"
        srcDoc={exampleDocument(
          mode,
          mode.kind === 'tester'
            ? apiTesterBody(mode.url.href, props.html, t, mode.requestMode)
            : props.html
        )}
        className='h-96 w-full rounded-md border bg-transparent'
      />
    </section>
  )
}
