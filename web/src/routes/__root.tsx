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
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { ReactQueryDevtools } from '@tanstack/react-query-devtools'
import {
  createRootRouteWithContext,
  Outlet,
  redirect,
  useLocation,
  useNavigate,
} from '@tanstack/react-router'
import { TanStackRouterDevtools } from '@tanstack/react-router-devtools'
import { useEffect } from 'react'

import { NavigationProgress } from '@/components/navigation-progress'
import { Toaster } from '@/components/ui/sonner'
import { ThemeCustomizationProvider } from '@/context/theme-customization-provider'
import { PopupAd } from '@/features/ads/components/popup-ad'
import { LiveSupportWidget } from '@/features/tickets/components/live-support-widget'
import { GlobalWarningDialog } from '@/features/warnings/components/global-warning-dialog'
import { saveAffiliateCode } from '@/features/auth/lib/storage'
import { GeneralError } from '@/features/errors/general-error'
import { NotFoundError } from '@/features/errors/not-found-error'
import { getSetupStatus } from '@/features/setup/api'
import { useSystemConfig } from '@/hooks/use-system-config'
import {
  bootstrapAuthentication,
  clearAuthenticatedClientState,
  clearAuthentication,
} from '@/lib/auth-session'
import { subscribeAuthSessionEvents } from '@/lib/auth-session-sync'
import { resolveLegacyRoute } from '@/lib/legacy-route'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

function RootComponent() {
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()

  // Load system configuration (logo, system name, etc.) from backend
  useSystemConfig({ autoLoad: true })

  // 20-second presence heartbeat for all authenticated users and guests.
  // Uses a persistent localStorage visitor ID so multiple browser tabs map to 1 active online user.
  useEffect(() => {
    const VISITOR_KEY = 'site_visitor_id'
    const getVisitorId = (): string => {
      try {
        let vid = window.localStorage.getItem(VISITOR_KEY)
        if (!vid) {
          vid =
            typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
              ? crypto.randomUUID()
              : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
          window.localStorage.setItem(VISITOR_KEY, vid)
        }
        return vid
      } catch {
        return ''
      }
    }

    const sendHeartbeat = () => {
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
        return
      }
      const { user, session, accessToken } = useAuthStore.getState().auth
      if (user && session && accessToken) {
        api.post('/api/user/heartbeat', undefined, { skipErrorHandler: true }).catch(() => {})
      } else {
        const visitorId = getVisitorId()
        api
          .post('/api/public/heartbeat', { visitor_id: visitorId }, { skipErrorHandler: true })
          .catch(() => {})
      }
    }

    sendHeartbeat()
    const interval = setInterval(sendHeartbeat, 20000)
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        sendHeartbeat()
      }
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      clearInterval(interval)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [])

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const aff = params.get('aff')?.trim()
    if (aff) {
      saveAffiliateCode(aff)
    }

    const sanitizeUtm = (raw: string | null): string => {
      if (!raw) return ''
      const cleaned = raw.trim().slice(0, 120)
      if (!cleaned) return ''
      if (
        /[<>"'`\\{};\x00-\x1f\x7f]/.test(cleaned) ||
        /(?:javascript|vbscript):|data:\s*text\/html|on[a-z]{2,20}\s*=/i.test(cleaned)
      ) {
        return ''
      }
      return cleaned
    }
    const utmPayload = {
      utm_source: sanitizeUtm(params.get('utm_source')),
      utm_medium: sanitizeUtm(params.get('utm_medium')),
      utm_campaign: sanitizeUtm(params.get('utm_campaign')),
      utm_term: sanitizeUtm(params.get('utm_term')),
      utm_content: sanitizeUtm(params.get('utm_content')),
    }
    const hasUtm = Object.values(utmPayload).some((v) => v.length > 0)
    if (hasUtm) {
      const dedupeKey = `utm_tracked_${JSON.stringify(utmPayload)}`
      try {
        if (!window.sessionStorage.getItem(dedupeKey)) {
          window.sessionStorage.setItem(dedupeKey, '1')
          api
            .post('/api/public/utm/track', utmPayload, { skipErrorHandler: true })
            .catch(() => {})
        }
      } catch {
        api
          .post('/api/public/utm/track', utmPayload, { skipErrorHandler: true })
          .catch(() => {})
      }
    }
  }, [])

  useEffect(
    () =>
      useAuthStore.subscribe((state, previousState) => {
        const sid = state.auth.session?.sid
        const previousSID = previousState.auth.session?.sid
        if (sid !== previousSID) {
          queryClient.clear()
        }
      }),
    [queryClient]
  )

  useEffect(
    () =>
      subscribeAuthSessionEvents((event) => {
        const currentSID = useAuthStore.getState().auth.session?.sid

        if (event.kind === 'authenticated') {
          if (event.sid === currentSID) return
          if (currentSID) {
            clearAuthentication(false)
          }
          window.location.reload()
          return
        }

        if (currentSID && event.sid === currentSID) {
          clearAuthenticatedClientState(queryClient, false)
          void navigate({ to: '/sign-in', replace: true })
        }
      }),
    [navigate, queryClient]
  )

  return (
    <ThemeCustomizationProvider>
      <NavigationProgress />
      <Outlet />
      {/* The page of the client of the installation and initial site setup have no support button. */}
      {!location.pathname.startsWith('/client') &&
        !location.pathname.startsWith('/setup') && <LiveSupportWidget />}
      {/* The popup campaign opens over any page of the site except the blog and setup. */}
      {!location.pathname.startsWith('/blog') &&
        !location.pathname.startsWith('/client') &&
        !location.pathname.startsWith('/setup') && <PopupAd />}
      {!location.pathname.startsWith('/setup') &&
        !location.pathname.startsWith('/banned') &&
        !location.pathname.startsWith('/sign-in') && <GlobalWarningDialog />}
      <Toaster closeButton duration={5000} position='top-center' richColors />
      {import.meta.env.MODE === 'development' && (
        <>
          <ReactQueryDevtools buttonPosition='bottom-left' />
          <TanStackRouterDevtools position='bottom-right' />
        </>
      )}
    </ThemeCustomizationProvider>
  )
}

// 缓存 setup 状态检查结果，避免每次导航都重复调用 API
// 使用 localStorage 持久化，避免页面刷新后重复检查
const SETUP_CHECKED_KEY = 'setup_status_checked'

function getSetupStatusFromCache(): boolean {
  try {
    if (typeof window !== 'undefined') {
      return window.localStorage.getItem(SETUP_CHECKED_KEY) === 'true'
    }
  } catch {
    /* empty */
  }
  return false
}

function setSetupStatusCache(value: boolean): void {
  try {
    if (typeof window !== 'undefined') {
      if (value) {
        window.localStorage.setItem(SETUP_CHECKED_KEY, 'true')
      } else {
        window.localStorage.removeItem(SETUP_CHECKED_KEY)
      }
    }
  } catch {
    /* empty */
  }
}

// 内存中的标记，避免同一会话中重复检查
let setupStatusChecked = getSetupStatusFromCache()

export const Route = createRootRouteWithContext<{
  queryClient: QueryClient
}>()({
  // 应用初始化与路由解析前统一校验会话
  beforeLoad: async ({ location }) => {
    const legacyTarget = resolveLegacyRoute(location.href)
    if (legacyTarget) {
      throw redirect({ href: legacyTarget, replace: true })
    }

    const pathname = location?.pathname || ''
    const needsSetupCheck =
      !setupStatusChecked && !pathname.startsWith('/setup')
    const authBootstrap = bootstrapAuthentication()

    // 只检查 setup 状态（如果需要）
    if (needsSetupCheck) {
      const [status] = await Promise.all([
        getSetupStatus().catch((error) => {
          if (import.meta.env.DEV) {
            // eslint-disable-next-line no-console
            console.warn('[root.beforeLoad] setup status check failed', error)
          }
          return null
        }),
        authBootstrap,
      ])

      if (status?.success && status.data && !status.data.status) {
        throw redirect({ to: '/setup' })
      }
      setupStatusChecked = true
      setSetupStatusCache(true)
    } else {
      await authBootstrap
    }
  },
  component: RootComponent,
  notFoundComponent: NotFoundError,
  errorComponent: GeneralError,
})
