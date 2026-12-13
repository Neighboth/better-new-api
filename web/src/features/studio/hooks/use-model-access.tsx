import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { api } from '@/lib/api'

import {
  StudioDiscordGateDialog,
  type StudioDiscordGateStatus,
} from '../components/studio-discord-gate-dialog'

type AccessState = {
  model: string
  status: StudioDiscordGateStatus
  open: boolean
}

// Regex, suffix and alias resolution belong to the gateway. The dialog must
// track the actual denied model, which can differ from the composer selection.
export function useModelAccess(selected = '', displayName = '') {
  const { t } = useTranslation()
  const [access, setAccess] = useState<AccessState | null>(null)
  const revision = useRef(0)
  const paused = useRef({ model: '', until: 0 })
  const previousSelection = useRef('')
  const previousStatus = useRef<{ model: string; verified: boolean } | null>(
    null
  )
  const timer = useRef<number | undefined>(undefined)
  const stopChecks = useCallback(() => {
    revision.current++
    window.clearTimeout(timer.current)
  }, [])

  const checkAccess = useCallback(
    async function check(model: string, prompt = true): Promise<boolean> {
      if (!model) return false
      const remaining = paused.current.until - Date.now()
      if (model === paused.current.model && remaining > 0) {
        if (!prompt && remaining <= 2147483647) {
          window.clearTimeout(timer.current)
          timer.current = window.setTimeout(
            () => void check(model, false),
            remaining
          )
        }
        if (prompt) {
          toast.error(
            t(
              'Discord membership verification is unavailable. Please try again later.'
            )
          )
        }
        return false
      }
      const id = ++revision.current
      window.clearTimeout(timer.current)
      let status: StudioDiscordGateStatus | undefined
      try {
        const response = await api.get<{
          success: boolean
          data?: StudioDiscordGateStatus
        }>('/api/user/studio/discord-gate/status', {
          params: { model },
          skipErrorHandler: true,
          skipBusinessError: true,
        })
        if (response.data?.success) status = response.data.data
      } catch {
        // Do not automatically retry transport failures or HTTP throttling.
      }
      if (id !== revision.current) return false
      if (!status) {
        if (prompt) {
          toast.error(
            t(
              'Discord membership verification is unavailable. Please try again later.'
            )
          )
        }
        return false
      }
      const allowed =
        !status.active || (status.discord_linked && status.in_server)
      if (
        status.active &&
        allowed &&
        previousStatus.current?.model === model &&
        !previousStatus.current.verified
      ) {
        toast.success(
          t(
            'Discord server membership verified! You can now generate with this model.'
          )
        )
      }
      previousStatus.current = status.active
        ? { model, verified: allowed }
        : null
      const current = status
      setAccess((previous) => {
        const wasOpen = previous?.model === model && previous.open
        const lostAccess =
          previous?.model === model && previous.status.in_server
        return {
          model,
          status: current,
          open: !allowed && (prompt || wasOpen || lostAccess),
        }
      })
      if (status.active && (model === selected || !allowed)) {
        const delay = Math.max(1, status.retry_after || 0) * 1000
        if (status.retry_after) {
          paused.current = { model, until: Date.now() + delay }
        }
        // A very long Retry-After must not wrap a browser timer to 1 ms.
        if (delay <= 2147483647) {
          timer.current = window.setTimeout(
            () => void check(model, false),
            delay
          )
        }
      }
      return allowed
    },
    [selected, t]
  )

  useEffect(() => {
    const changed =
      previousSelection.current !== '' && previousSelection.current !== selected
    previousSelection.current = selected
    if (selected) void checkAccess(selected, changed)
    return stopChecks
  }, [selected, checkAccess, stopChecks])

  const accessDialog = access?.open ? (
    <StudioDiscordGateDialog
      open
      onOpenChange={(open) => {
        if (open) return
        if (selected === access.model) {
          setAccess({ ...access, open: false })
        } else {
          stopChecks()
          setAccess(null)
          if (selected) void checkAccess(selected, false)
        }
      }}
      status={access.status}
      modelDisplayName={
        access.model === selected && displayName ? displayName : access.model
      }
      onRefreshStatus={async () => {
        await checkAccess(access.model)
      }}
    />
  ) : null
  return { checkAccess, accessDialog }
}
