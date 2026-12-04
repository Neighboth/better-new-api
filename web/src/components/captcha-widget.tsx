/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

declare global {
  interface Window {
    grecaptcha?: {
      render: (
        element: HTMLElement,
        options: Record<string, unknown>
      ) => number
      ready?: (callback: () => void) => void
    }
    hcaptcha?: {
      render: (
        element: HTMLElement,
        options: Record<string, unknown>
      ) => number
    }
  }
}

interface ThirdPartyCaptchaProps {
  siteKey: string
  onVerify: (token: string) => void
  onExpire?: () => void
  onError?: () => void
}

function useCaptchaScript(
  scriptId: string,
  src: string,
  isReady: () => boolean,
  render: () => void,
  onLoadError: (() => void) | undefined,
  deps: unknown[]
) {
  useEffect(() => {
    if (isReady()) {
      render()
      return
    }
    const existing = document.querySelector(`#${scriptId}`)
    if (!existing) {
      const script = document.createElement('script')
      script.id = scriptId
      script.src = src
      script.async = true
      script.defer = true
      script.addEventListener('load', () => render())
      script.addEventListener('error', () => {
        script.remove()
        onLoadError?.()
      })
      document.head.appendChild(script)
      return
    }
    // Script tag exists but not loaded yet - poll briefly, then give up and
    // remove the dead tag so the next attempt re-injects a fresh one.
    const startedAt = Date.now()
    const timer = window.setInterval(() => {
      if (isReady()) {
        window.clearInterval(timer)
        render()
      } else if (Date.now() - startedAt > 10000) {
        window.clearInterval(timer)
        existing.remove()
        onLoadError?.()
      }
    }, 200)
    return () => window.clearInterval(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)
}

export function RecaptchaWidget({
  siteKey,
  onVerify,
  onExpire,
  onError,
}: ThirdPartyCaptchaProps) {
  const ref = useRef<HTMLDivElement | null>(null)
  const widgetIdRef = useRef<number | null>(null)
  const callbacksRef = useRef({ onVerify, onExpire, onError })
  callbacksRef.current = { onVerify, onExpire, onError }

  useCaptchaScript(
    'google-recaptcha',
    'https://www.google.com/recaptcha/api.js?render=explicit',
    () => Boolean(window.grecaptcha?.render),
    () => {
      // With render=explicit the API can be present before it is ready;
      // grecaptcha.ready() is the only safe point to call render().
      const doRender = () => {
        if (!ref.current || !window.grecaptcha) return
        // Do not re-render if already rendered in this container
        if (widgetIdRef.current !== null || ref.current.hasChildNodes()) return
        try {
          widgetIdRef.current = window.grecaptcha.render(ref.current, {
            sitekey: siteKey,
            callback: (token: string) => callbacksRef.current.onVerify(token),
            'expired-callback': () => callbacksRef.current.onExpire?.(),
            'error-callback': () => callbacksRef.current.onError?.(),
          })
        } catch (e) {
          // If already rendered, do not trigger error
          if (!ref.current?.hasChildNodes()) {
            callbacksRef.current.onError?.()
          }
        }
      }
      if (window.grecaptcha?.ready) {
        window.grecaptcha.ready(doRender)
      } else {
        doRender()
      }
    },
    () => callbacksRef.current.onError?.(),
    [siteKey]
  )

  useEffect(() => {
    return () => {
      widgetIdRef.current = null
    }
  }, [])

  return <div ref={ref} />
}

export function HCaptchaWidget({
  siteKey,
  onVerify,
  onExpire,
  onError,
}: ThirdPartyCaptchaProps) {
  const ref = useRef<HTMLDivElement | null>(null)
  const widgetIdRef = useRef<number | null>(null)
  const callbacksRef = useRef({ onVerify, onExpire, onError })
  callbacksRef.current = { onVerify, onExpire, onError }

  useCaptchaScript(
    'hcaptcha-script',
    'https://js.hcaptcha.com/1/api.js?render=explicit',
    () => Boolean(window.hcaptcha?.render),
    () => {
      if (!ref.current || !window.hcaptcha) return
      if (widgetIdRef.current !== null || ref.current.hasChildNodes()) return
      try {
        widgetIdRef.current = window.hcaptcha.render(ref.current, {
          sitekey: siteKey,
          callback: (token: string) => callbacksRef.current.onVerify(token),
          'expired-callback': () => callbacksRef.current.onExpire?.(),
          'error-callback': () => callbacksRef.current.onError?.(),
        })
      } catch {
        if (!ref.current?.hasChildNodes()) {
          callbacksRef.current.onError?.()
        }
      }
    },
    () => callbacksRef.current.onError?.(),
    [siteKey]
  )

  useEffect(() => {
    return () => {
      widgetIdRef.current = null
    }
  }, [])

  return <div ref={ref} />
}

/**
 * ALTCHA is an open source, self-hosted proof-of-work captcha. The widget
 * solves the challenge issued by this installation and hands back a signed
 * payload which the server verifies with its own HMAC key.
 */
export function AltchaWidget({
  onVerify,
  onExpire,
  onError,
}: Omit<ThirdPartyCaptchaProps, 'siteKey'>) {
  const { t, i18n } = useTranslation()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [failed, setFailed] = useState(false)
  const callbacksRef = useRef({ onVerify, onExpire, onError })
  callbacksRef.current = { onVerify, onExpire, onError }

  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    container.innerHTML = ''
    setFailed(false)

    const widget = document.createElement('altcha-widget')
    widget.setAttribute('challengeurl', '/api/captcha/altcha')
    widget.setAttribute('auto', 'onload')
    widget.setAttribute('hidelogo', '')
    widget.setAttribute('hidefooter', '')
    const language = (i18n.language || 'en').split('-')[0]
    if (language) {
      widget.setAttribute('language', language)
    }

    const handleStateChange = (event: Event) => {
      const detail = (
        event as CustomEvent<{ state?: string; payload?: string }>
      ).detail
      if (detail?.state === 'verified') {
        // The payload is normally in the event detail; older builds only put
        // it into the hidden input the widget renders.
        const fromInput = widget.querySelector('input')?.value ?? ''
        const payload = detail.payload || fromInput
        if (payload) {
          callbacksRef.current.onVerify(payload)
        } else {
          setFailed(true)
          callbacksRef.current.onError?.()
        }
        return
      }
      if (detail?.state === 'expired') {
        callbacksRef.current.onExpire?.()
        return
      }
      if (detail?.state === 'error') {
        // The widget could not fetch or solve the challenge (offline, blocked
        // CDN, server error). Show a retry instead of an empty box.
        setFailed(true)
        callbacksRef.current.onError?.()
      }
    }

    widget.addEventListener('statechange', handleStateChange)
    container.appendChild(widget)

    return () => {
      widget.removeEventListener('statechange', handleStateChange)
      widget.remove()
    }
  }, [attempt, i18n.language])

  return (
    <div className='space-y-2'>
      <div ref={containerRef} className='flex justify-center' />
      {failed && (
        <div className='flex flex-col items-center gap-1'>
          <p className='text-muted-foreground text-xs'>
            {t('The captcha could not be loaded')}
          </p>
          <Button
            onClick={() => setAttempt((value) => value + 1)}
            size='sm'
            type='button'
            variant='outline'
          >
            {t('Retry')}
          </Button>
        </div>
      )}
      <AltchaScript />
    </div>
  )
}

/** Loads the ALTCHA widget script from the official CDN exactly once. */
function AltchaScript() {
  useEffect(() => {
    const scriptId = 'altcha-widget'
    if (document.querySelector(`#${scriptId}`)) return

    const script = document.createElement('script')
    script.id = scriptId
    script.type = 'module'
    script.async = true
    // Pin the v2 client: the challenge endpoint below uses the v2
    // `challengeurl`/`maxnumber` contract. The unversioned CDN URL is moving
    // to v3, whose challenge document and `challenge` attribute differ.
    script.src =
      'https://cdn.jsdelivr.net/npm/altcha@2.2.4/dist/altcha.min.js'
    document.head.appendChild(script)
  }, [])

  return null
}

/**
 * The two hosts of the MTCaptcha client. The primary is the one the provider
 * documents; the second is its mirror and is used only when the first one does
 * not answer.
 */
const MTCAPTCHA_SOURCES = [
  'https://service.mtcaptcha.com/mtcv1/client/mtcaptcha.min.js',
  'https://service2.mtcaptcha.com/mtcv1/client/mtcaptcha2.min.js',
]

type MTCaptchaWindow = Window & {
  mtcaptchaConfig?: Record<string, unknown>
  mtcaptcha?: {
    renderUI?: (selector: string, config?: Record<string, unknown>) => void
  }
}

function mtcaptchaLoaded(): boolean {
  return Boolean((window as MTCaptchaWindow).mtcaptcha?.renderUI)
}

/**
 * Loads the MTCaptcha client ahead of time.
 *
 * The client is a small script from a third party, and opening the dialog
 * first made the reader wait for it on an empty box: the download started when
 * the dialog opened. The auth pages call this as soon as they know that
 * MTCaptcha is one of the providers, so the script (and its DNS lookup) is done
 * before a challenge is needed.
 */
export function preloadMTCaptchaScript(): void {
  if (typeof document === 'undefined') return
  // The DNS lookup and the TLS handshake are most of the perceived delay:
  // warm them up before the script is even needed.
  for (const host of ['https://service.mtcaptcha.com', 'https://service2.mtcaptcha.com']) {
    if (document.querySelector(`link[rel="preconnect"][href="${host}"]`)) continue
    const link = document.createElement('link')
    link.rel = 'preconnect'
    link.href = host
    link.crossOrigin = 'anonymous'
    document.head.appendChild(link)
  }
  if (mtcaptchaLoaded()) return
  if (document.querySelector('#mtcaptcha-client')) return

  const script = document.createElement('script')
  script.id = 'mtcaptcha-client'
  script.async = true
  script.src = MTCAPTCHA_SOURCES[0]
  document.head.appendChild(script)
}

/**
 * MTCaptcha renders its own challenge widget and reports the verified token
 * through the global callbacks configured before the script loads.
 */
export function MTCaptchaWidget({
  siteKey,
  onVerify,
  onExpire,
  onError,
}: ThirdPartyCaptchaProps) {
  const { t } = useTranslation()
  const ref = useRef<HTMLDivElement | null>(null)
  const [rendered, setRendered] = useState(false)
  const callbacksRef = useRef({ onVerify, onExpire, onError })
  callbacksRef.current = { onVerify, onExpire, onError }

  useEffect(() => {
    const container = ref.current
    if (!container) return

    container.innerHTML = ''
    setRendered(false)
    const widgetId = `mtcaptcha-${Math.random().toString(36).slice(2, 10)}`
    const target = document.createElement('div')
    target.id = widgetId
    target.className = 'mtcaptcha'
    container.appendChild(target)

    if (!siteKey) {
      // Without a site key the provider cannot render anything: report it so
      // the dialog can fall back instead of showing an empty box.
      callbacksRef.current.onError?.()
      return
    }

    const globalWindow = window as MTCaptchaWindow

    // MTCaptcha exposes `mtcaptcha.renderUI(domId, config)`, not a
    // `render(options)` method. The old call silently never drew the widget,
    // which is why the box stayed on "Loading the captcha" forever.
    const config: Record<string, unknown> = {
      sitekey: siteKey,
      render: 'explicit',
      domId: widgetId,
      'rendered-callback': () => {
        setRendered(true)
      },
      'verified-callback': (state: { verifiedToken?: string }) => {
        const token = state?.verifiedToken
        if (typeof token === 'string' && token) {
          callbacksRef.current.onVerify(token)
        } else {
          callbacksRef.current.onError?.()
        }
      },
      'verifyexpired-callback': () => callbacksRef.current.onExpire?.(),
      'error-callback': () => callbacksRef.current.onError?.(),
    }
    globalWindow.mtcaptchaConfig = config

    let sourceIndex = 0
    let disposed = false
    let renderRequested = false
    const startedAt = Date.now()
    let attemptStartedAt = startedAt

    const isDrawn = () =>
      target.childElementCount > 0 &&
      Boolean(target.querySelector('iframe, [id^="mtcap"]'))

    const loadSource = (index: number) => {
      document.querySelector('#mtcaptcha-client')?.remove()
      const script = document.createElement('script')
      script.id = 'mtcaptcha-client'
      script.async = true
      script.src = MTCAPTCHA_SOURCES[index]
      script.addEventListener('error', () => {
        script.dataset.failed = 'true'
      })
      script.addEventListener('load', () => {
        renderRequested = false
      })
      document.head.appendChild(script)
    }

    const requestRender = () => {
      if (!mtcaptchaLoaded() || renderRequested) return
      renderRequested = true
      try {
        globalWindow.mtcaptcha?.renderUI?.(widgetId, config)
      } catch {
        renderRequested = false
      }
    }

    const watchdog = window.setInterval(() => {
      if (disposed) return
      if (isDrawn()) {
        setRendered(true)
        window.clearInterval(watchdog)
        return
      }
      if (mtcaptchaLoaded()) {
        requestRender()
        if (Date.now() - startedAt > 20000) {
          window.clearInterval(watchdog)
          callbacksRef.current.onError?.()
        }
        return
      }
      const script = document.querySelector(
        '#mtcaptcha-client'
      ) as HTMLScriptElement | null
      const failed = script?.dataset.failed === 'true'
      if (!failed && Date.now() - attemptStartedAt < 8000) return
      if (sourceIndex < MTCAPTCHA_SOURCES.length - 1) {
        sourceIndex += 1
        attemptStartedAt = Date.now()
        renderRequested = false
        loadSource(sourceIndex)
        return
      }
      window.clearInterval(watchdog)
      callbacksRef.current.onError?.()
    }, 400)

    if (mtcaptchaLoaded()) {
      requestRender()
    } else if (!document.querySelector('#mtcaptcha-client')) {
      loadSource(0)
    }

    return () => {
      disposed = true
      window.clearInterval(watchdog)
      container.innerHTML = ''
    }
  }, [siteKey])

  return (
    <div className='w-full space-y-2'>
      <div className='flex justify-center' ref={ref} />
      {!rendered && (
        <p className='text-muted-foreground text-center text-xs'>
          {t('Loading the captcha…')}
        </p>
      )}
    </div>
  )
}
