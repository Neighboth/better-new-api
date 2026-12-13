import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { apiTesterBody } from './api-tester-document'
import type { InteractiveMode } from './interactive-fence'

function exampleDocument(mode: InteractiveMode, body: string) {
  const connect = mode.kind === 'offline' ? "'none'" : mode.url.origin
  const embed = mode.kind === 'online' ? mode.url.origin : "'none'"
  const policy = `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; connect-src ${connect}; frame-src ${embed}; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action ${embed};`
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1"></head><body>${body}</body></html>`
}

export function BlogInteractiveExample(props: {
  html: string
  mode: InteractiveMode
}) {
  const { t } = useTranslation()
  const [running, setRunning] = useState(false)
  const supported =
    typeof HTMLIFrameElement !== 'undefined' &&
    'credentialless' in HTMLIFrameElement.prototype
  const mode = props.mode
  const title =
    mode.kind === 'tester' ? t('API tester') : t('Interactive example')
  let start = t('Run interactive example')
  let notice = t(
    'Interactive examples run in a credentialless, isolated frame without site data. Fetches and external resources are blocked; CORS is not bypassed.'
  )
  let destination = ''
  if (mode.kind === 'online') {
    start = t('Run online example')
    notice = t(
      'Author scripts can read your input and use external forms, frames and requests. Do not enter secrets. Destination:'
    )
    destination = mode.url.origin
  } else if (mode.kind === 'tester') {
    start = t('Open API tester')
    notice = t(
      'Send shares your input and optional Bearer key with this endpoint. Verify it first. Never enter a site key.'
    )
    destination = mode.url.href
  }

  return (
    <section
      className='my-4 space-y-3 rounded-lg border p-3'
      aria-label={title}
    >
      <p className='text-muted-foreground text-xs'>
        {notice}
        {destination && (
          <code dir='ltr' className='text-foreground mt-1 block break-all'>
            {destination}
          </code>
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
        onClick={() => setRunning(!running)}
        aria-expanded={running}
      >
        {running ? t('Stop interactive example') : start}
      </Button>
      {supported && running && (
        <iframe
          title={title}
          sandbox={
            mode.kind === 'online'
              ? 'allow-scripts allow-forms'
              : 'allow-scripts'
          }
          referrerPolicy='no-referrer'
          {...{ credentialless: '' }}
          allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; payment 'none'; usb 'none'; fullscreen 'none'"
          srcDoc={exampleDocument(
            mode,
            mode.kind === 'tester'
              ? apiTesterBody(mode.url.href, props.html, t)
              : props.html
          )}
          className='h-96 w-full rounded-md border bg-white'
        />
      )}
    </section>
  )
}
