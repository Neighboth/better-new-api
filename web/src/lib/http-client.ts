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
import axios, { type AxiosRequestConfig } from 'axios'
import { t } from 'i18next'
import { toast } from 'sonner'

import {
  applyAuthRotation,
  clearAuthentication,
  hasSessionHint,
  refreshAuthentication,
} from '@/lib/auth-session'
import { getLocalizedServerErrorMessage } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

declare module 'axios' {
  export interface AxiosRequestConfig {
    skipBusinessError?: boolean
    skipErrorHandler?: boolean
    disableDuplicate?: boolean
    skipAuthRefresh?: boolean
    authRetry?: boolean
    acceptAuthRotation?: boolean
  }
}

export type ApiRequestConfig = AxiosRequestConfig

export const api = axios.create({
  baseURL: '',
  withCredentials: true,
  headers: {
    'Cache-Control': 'no-store',
  },
})

const inFlightGet = new Map<string, Promise<unknown>>()
const originalGet = api.get.bind(api)

api.get = ((url: string, config: ApiRequestConfig = {}) => {
  if (config.disableDuplicate) return originalGet(url, config)

  const params = config.params ? JSON.stringify(config.params) : '{}'
  const sessionSID = useAuthStore.getState().auth.session?.sid || 'anonymous'
  const key = `${sessionSID}:${url}?${params}`
  const existingRequest = inFlightGet.get(key)
  if (existingRequest) return existingRequest

  const request = originalGet(url, config).finally(() => {
    inFlightGet.delete(key)
  })
  inFlightGet.set(key, request)
  return request
}) as typeof api.get

function redirectToSignIn(): void {
  if (
    typeof window !== 'undefined' &&
    window.location.pathname !== '/sign-in'
  ) {
    window.location.replace('/sign-in')
  }
}

// Background polls and layout-level queries can fail with the same message
// over and over (for example while a session or a stale route param heals).
// Collapse identical error toasts for a short window so one failure does not
// flood the screen with duplicates.
const recentErrorToasts = new Map<string, number>()
const ERROR_TOAST_DEDUPE_MS = 8000

function toastErrorOnce(message: string): void {
  const now = Date.now()
  const last = recentErrorToasts.get(message) ?? 0
  if (now - last < ERROR_TOAST_DEDUPE_MS) return
  recentErrorToasts.set(message, now)
  if (recentErrorToasts.size > 50) {
    for (const [key, ts] of recentErrorToasts) {
      if (now - ts >= ERROR_TOAST_DEDUPE_MS) recentErrorToasts.delete(key)
    }
  }
  toast.error(message)
}

api.interceptors.response.use(
  (response) => {
    if (response.config.acceptAuthRotation && response.data?.success === true) {
      applyAuthRotation(response.data.data)
    }

    if (
      !response.config.skipBusinessError &&
      typeof response.data?.success === 'boolean' &&
      !response.data.success
    ) {
      const localized = getLocalizedServerErrorMessage(response.data, t)
      toastErrorOnce(localized ?? response.data.message ?? t('Request failed'))
    }
    return response
  },
  async (error) => {
    if (axios.isCancel(error) || error?.name === 'AbortError') throw error
    const config = error?.config as ApiRequestConfig | undefined
    const skipErrorHandler = config?.skipErrorHandler
    const status = error?.response?.status

    if (status === 401) {
      const hasSession = Boolean(useAuthStore.getState().auth.user)
      if (!hasSession && !hasSessionHint()) {
        // No refresh cookie hint: this request was anonymous, so probing the
        // refresh endpoint would only add a guaranteed 401 to the console.
        clearAuthentication(false)
      } else if (config && !config.skipAuthRefresh && !config.authRetry) {
        config.authRetry = true
        const outcome = await refreshAuthentication()
        if (outcome.kind === 'authenticated') {
          const token = useAuthStore.getState().auth.accessToken
          if (token) {
            config.headers = {
              ...config.headers,
              Authorization: `Bearer ${token}`,
            }
          }
          return api.request(config)
        }

        if (outcome.kind === 'anonymous' || outcome.kind === 'out_of_sync') {
          const hadSession = Boolean(useAuthStore.getState().auth.user)
          if (!skipErrorHandler && hadSession) {
            toast.error(t('Session expired!'))
          }
          if (hadSession) redirectToSignIn()
        }
      } else if (config?.authRetry) {
        const hadSession = Boolean(useAuthStore.getState().auth.user)
        clearAuthentication(false)
        if (!skipErrorHandler && hadSession) toast.error(t('Session expired!'))
        if (hadSession) redirectToSignIn()
      } else if (!skipErrorHandler) {
        const hadSession = Boolean(useAuthStore.getState().auth.user)
        if (hadSession) {
          toast.error(t('Session expired!'))
        }
      }
    } else if (status === 413) {
      if (!skipErrorHandler) {
        const serverMessage =
          error?.response?.data?.error?.message ||
          error?.response?.data?.message
        toastErrorOnce(
          serverMessage ||
            t('The file is too large. Please choose a smaller file.')
        )
      }
    } else if (status === 429) {
      if (!skipErrorHandler) {
        const retryAfterHeader =
          error?.response?.headers?.['retry-after'] ??
          error?.response?.headers?.['Retry-After']
        const retryAfter = Number.parseInt(String(retryAfterHeader ?? ''), 10)
        const serverMessage =
          error?.response?.data?.error?.message ||
          error?.response?.data?.message
        let message: string
        if (Number.isFinite(retryAfter) && retryAfter > 0) {
          const totalSecs = Math.max(1, Math.floor(retryAfter))
          const hours = Math.floor(totalSecs / 3600)
          const minutes = Math.floor((totalSecs % 3600) / 60)
          const secs = totalSecs % 60
          const parts: string[] = []
          if (hours > 0) parts.push(`${hours} ${t('hours')}`)
          if (minutes > 0) parts.push(`${minutes} ${t('minutes')}`)
          if (secs > 0 || parts.length === 0) {
            parts.push(`${secs} ${t('seconds')}`)
          }
          message = t(
            'Rate limit exceeded. Please try again in {{duration}}.',
            {
              duration: parts.join(' '),
            }
          )
        } else {
          message =
            getLocalizedServerErrorMessage(error, t) ||
            serverMessage ||
            t('Too many requests, please try again later.')
        }
        toastErrorOnce(message)
      }
    } else if (status === 503) {
      const isMaintenance =
        error?.response?.data?.error?.code === 'maintenance_mode' ||
        error?.response?.data?.type === 'maintenance' ||
        (typeof error?.response?.data === 'string' &&
          (error.response.data.includes('Bakım') ||
            error.response.data.includes('maintenance')))

      const pathname =
        typeof window !== 'undefined' ? window.location.pathname : ''
      const isAuthPage =
        pathname === '/sign-in' ||
        pathname === '/sign-up' ||
        pathname === '/login' ||
        pathname === '/register'

      if (isMaintenance && !isAuthPage && typeof window !== 'undefined') {
        window.location.replace('/')
      }
      if (
        !isMaintenance &&
        !skipErrorHandler &&
        error?.response?.data?.code === 'PUBLIC_AUTH_UNAVAILABLE'
      ) {
        toastErrorOnce(
          getLocalizedServerErrorMessage(error, t) ||
            t('Service temporarily unavailable. Please try again later.')
        )
      }
      // Maintenance navigation still avoids generic failure toasts.
    } else if (!skipErrorHandler) {
      const localized = getLocalizedServerErrorMessage(error, t)
      const message =
        localized ??
        error?.response?.data?.message ??
        error?.message ??
        t('Request failed')
      toastErrorOnce(message)
    }
    throw error
  }
)

api.interceptors.request.use(async (config) => {
  const auth = useAuthStore.getState().auth
  const nowSec = Math.floor(Date.now() / 1000)
  if (
    !config.skipAuthRefresh &&
    auth.session &&
    auth.accessToken &&
    auth.accessExpiresAt &&
    auth.accessExpiresAt <= nowSec + 60
  ) {
    await refreshAuthentication().catch(() => {})
  }

  const accessToken = useAuthStore.getState().auth.accessToken
  if (accessToken) {
    config.headers.Authorization = `Bearer ${accessToken}`
  }

  const locale = localStorage.getItem('i18nextLng')
  if (locale) {
    config.headers['Accept-Language'] = locale
  }

  return config
})
