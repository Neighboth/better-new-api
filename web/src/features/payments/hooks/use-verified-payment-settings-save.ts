import { useCallback, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import type { PaymentGatewayConfig } from '../types'

export interface PaymentGatewaySaveHandler {
  isDirty: boolean
  validate: () => Promise<boolean>
  save: () => Promise<unknown>
}

export type RegisterPaymentGatewaySave = (
  provider: PaymentGatewayConfig['provider'],
  handler: PaymentGatewaySaveHandler
) => () => void

export function useVerifiedPaymentSettingsSave() {
  const { t } = useTranslation()
  const handlers = useRef(new Map<string, PaymentGatewaySaveHandler>())
  const [isSaving, setIsSaving] = useState(false)
  const register = useCallback<RegisterPaymentGatewaySave>(
    (provider, handler) => {
      handlers.current.set(provider, handler)
      return () => {
        handlers.current.delete(provider)
      }
    },
    []
  )
  const save = useCallback(async () => {
    const changed = [...handlers.current.values()].filter(
      (handler) => handler.isDirty
    )
    if (changed.length === 0) return { success: true, changed: false }

    setIsSaving(true)
    try {
      const valid = await Promise.all(
        changed.map((handler) => handler.validate())
      )
      if (valid.some((value) => !value)) {
        toast.error(t('Check the payment provider settings before saving.'))
        return { success: false, changed: false }
      }
      for (const handler of changed) await handler.save()
      toast.success(t('Payment settings saved'))
      return { success: true, changed: true }
    } catch {
      toast.error(
        t(
          'Payment settings could not be saved. Check the provider configuration.'
        )
      )
      return { success: false, changed: false }
    } finally {
      setIsSaving(false)
    }
  }, [t])

  return { register, save, isSaving }
}
