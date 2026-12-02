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
import { useEffect, useRef } from 'react'

declare global {
  interface Window {
    turnstile?: {
      render: (element: HTMLElement, options: Record<string, unknown>) => string
      remove: (widgetId: string) => void
      reset: (widgetId?: string) => void
    }
  }
}

interface TurnstileProps {
  siteKey: string
  onVerify: (token: string) => void
  onExpire?: () => void
  onError?: () => void
  className?: string
}

export function Turnstile({
  siteKey,
  onVerify,
  onExpire,
  onError,
  className,
}: TurnstileProps) {
  const ref = useRef<HTMLDivElement | null>(null)
  const widgetIdRef = useRef<string | null>(null)
  const callbacksRef = useRef({ onVerify, onExpire, onError })
  callbacksRef.current = { onVerify, onExpire, onError }

  useEffect(() => {
    let unmounted = false
    let rendered = false

    const cleanupWidget = () => {
      if (widgetIdRef.current && window.turnstile?.remove) {
        try {
          window.turnstile.remove(widgetIdRef.current)
        } catch {
          // ignore
        }
        widgetIdRef.current = null
      }
    }

    const render = () => {
      if (unmounted || rendered || !ref.current || !window.turnstile) return
      rendered = true
      cleanupWidget()
      if (ref.current) {
        ref.current.innerHTML = ''
      }
      try {
        const id = window.turnstile.render(ref.current, {
          sitekey: siteKey,
          callback: (token: string) => {
            if (!unmounted) callbacksRef.current.onVerify(token)
          },
          'error-callback': () => {
            if (!unmounted) {
              ;(callbacksRef.current.onError ?? callbacksRef.current.onExpire)?.()
            }
          },
          'expired-callback': () => {
            if (!unmounted) callbacksRef.current.onExpire?.()
          },
        })
        widgetIdRef.current = id
      } catch {
        rendered = false
        if (!unmounted) callbacksRef.current.onError?.()
      }
    }

    if (window.turnstile) {
      render()
      return () => {
        unmounted = true
        cleanupWidget()
      }
    }
    const scriptId = 'cf-turnstile'

    const existing = document.querySelector(`#${scriptId}`)
    if (existing) {
      let pollTimer = 0
      let timeout = 0
      const onLoaded = () => {
        window.clearInterval(pollTimer)
        window.clearTimeout(timeout)
        render()
      }
      const giveUp = () => {
        window.clearInterval(pollTimer)
        window.clearTimeout(timeout)
        existing.remove()
        if (!unmounted) callbacksRef.current.onError?.()
      }
      pollTimer = window.setInterval(() => {
        if (window.turnstile) {
          onLoaded()
        }
      }, 200)
      timeout = window.setTimeout(giveUp, 10000)
      existing.addEventListener('load', onLoaded, { once: true })
      existing.addEventListener('error', giveUp, { once: true })
      return () => {
        unmounted = true
        window.clearInterval(pollTimer)
        window.clearTimeout(timeout)
        existing.removeEventListener('load', onLoaded)
        existing.removeEventListener('error', giveUp)
        cleanupWidget()
      }
    }
    const s = document.createElement('script')
    s.id = scriptId
    s.src =
      'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    s.async = true
    s.defer = true
    const onScriptError = () => {
      s.remove()
      if (!unmounted) callbacksRef.current.onError?.()
    }
    s.addEventListener('load', render, { once: true })
    s.addEventListener('error', onScriptError, { once: true })
    document.head.appendChild(s)

    return () => {
      unmounted = true
      s.removeEventListener('load', render)
      s.removeEventListener('error', onScriptError)
      cleanupWidget()
    }
  }, [siteKey])

  return <div ref={ref} className={className} />
}
