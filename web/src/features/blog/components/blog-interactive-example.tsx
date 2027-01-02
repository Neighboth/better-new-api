import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { requestBlogReaderGrant } from '../api'
import { blogServerBootstrap } from './blog-server-bootstrap'
import type { InteractiveMode } from './interactive-fence'

type ExampleProps = {
  html: string
  mode: InteractiveMode
  postId?: number
  locale?: string
  previewSource?: string
}

function exampleDocument(
  mode: InteractiveMode,
  body: string,
  token?: string,
  frameOrigins?: string[]
): string {
  const base =
    "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; worker-src 'none'; object-src 'none'; base-uri 'none';"
  let network = "connect-src 'none'; frame-src 'none'; form-action 'none';"
  let bootstrap = ''
  if (mode.kind === 'online' && mode.requestMode === 'client') {
    network = `connect-src ${mode.url.origin}; frame-src ${mode.url.origin}; form-action ${mode.url.origin};`
  } else if (mode.kind === 'online' && token) {
    const site = window.location.origin
    network = `connect-src ${site}/api/blog/proxy; frame-src ${site}/api/blog/proxy; form-action 'none';`
    bootstrap = `<script>${blogServerBootstrap(site, mode.url.origin, token, frameOrigins)}</script>`
  }
  const resize = `<script>addEventListener('DOMContentLoaded',function(){function fit(){parent.postMessage({type:'blog-example-size',height:Math.ceil(document.body.getBoundingClientRect().height+16)},'*')}new ResizeObserver(fit).observe(document.body);addEventListener('load',fit);fit()})</script>`
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${base} ${network}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width,initial-scale=1">${bootstrap}${resize}<style>html,body{overflow-x:hidden}iframe,img,video{max-width:100%;box-sizing:border-box}</style></head><body>${body}</body></html>`
}

function ExampleFrame(
  props: ExampleProps & { token?: string; frameOrigins?: string[] }
) {
  const { t } = useTranslation()
  const frame = useRef<HTMLIFrameElement>(null)
  const [height, setHeight] = useState(384)
  useEffect(() => {
    const resize = (event: MessageEvent) => {
      if (
        event.source !== frame.current?.contentWindow ||
        event.data?.type !== 'blog-example-size' ||
        !Number.isFinite(event.data.height)
      ) {
        return
      }
      setHeight(Math.min(20000, Math.max(80, event.data.height)))
    }
    window.addEventListener('message', resize)
    return () => window.removeEventListener('message', resize)
  }, [])
  return (
    <iframe
      ref={frame}
      title={t('Interactive example')}
      sandbox='allow-scripts allow-forms'
      referrerPolicy='no-referrer'
      {...{ credentialless: '' }}
      allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; payment 'none'; usb 'none'; fullscreen 'none'"
      srcDoc={exampleDocument(
        props.mode,
        props.html,
        props.token,
        props.frameOrigins
      )}
      style={{ height }}
      className='w-full rounded-md border bg-transparent'
    />
  )
}

function PublishedServerExample(
  props: ExampleProps & { postId: number; origin: string }
) {
  const { t } = useTranslation()
  const [expiredToken, setExpiredToken] = useState('')
  const grant = useQuery({
    queryKey: [
      'blog-reader-grant',
      props.postId,
      props.locale,
      props.origin,
      props.html,
      props.previewSource,
    ],
    queryFn: ({ signal }) =>
      requestBlogReaderGrant(
        {
          post_id: props.postId,
          locale: props.locale ?? '',
          html: props.html,
          origin: props.origin,
          source: props.previewSource,
        },
        signal
      ),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const token = grant.data?.token
  const expiresAt = grant.data?.expires_at ?? 0
  useEffect(() => {
    if (!token) {
      return
    }
    const timer = window.setTimeout(
      () => setExpiredToken(token),
      Math.max(0, expiresAt * 1000 - Date.now())
    )
    return () => window.clearTimeout(timer)
  }, [token, expiresAt])

  if (grant.isFetching) {
    return <p role='status'>{t('Preparing server example…')}</p>
  }
  const expired =
    token && (expiredToken === token || expiresAt * 1000 <= Date.now())
  if (grant.isError || !token || expired) {
    return (
      <div className='space-y-2 rounded-md border p-3 text-sm'>
        <p role='alert'>
          {expired
            ? t(
                'Server example access expired. Reload the example to continue.'
              )
            : t('Server example access could not be prepared.')}
        </p>
        <Button
          size='sm'
          variant='outline'
          onClick={() => void grant.refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }
  return (
    <ExampleFrame
      {...props}
      token={token}
      frameOrigins={grant.data?.frame_origins}
    />
  )
}

export function BlogInteractiveExample(props: ExampleProps) {
  const { t } = useTranslation()
  const supported =
    typeof HTMLIFrameElement !== 'undefined' &&
    'credentialless' in HTMLIFrameElement.prototype
  if (!supported) {
    return (
      <section
        className='text-muted-foreground my-4 rounded-lg border p-3 text-xs'
        aria-label={t('Interactive example')}
      >
        {t(
          'Interactive examples require a browser with credentialless frame support.'
        )}
      </section>
    )
  }
  if (props.mode.kind === 'online' && props.mode.requestMode === 'server') {
    if (
      (!props.postId || props.postId <= 0) &&
      props.previewSource === undefined
    ) {
      return <p>{t('Server examples are available on the published post.')}</p>
    }
    return (
      <section className='my-4' aria-label={t('Interactive example')}>
        <PublishedServerExample
          {...props}
          postId={props.postId ?? 0}
          origin={props.mode.url.origin}
        />
      </section>
    )
  }
  return (
    <section className='my-4' aria-label={t('Interactive example')}>
      <ExampleFrame {...props} />
    </section>
  )
}
