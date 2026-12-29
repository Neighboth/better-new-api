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
import { useCallback, useRef, useState } from 'react'

import { ConfirmDialog } from '@/components/confirm-dialog'

export type ConfirmDialogOptions = {
  title: React.ReactNode
  desc: React.JSX.Element | string
  confirmText?: React.ReactNode
  cancelBtnText?: string
  destructive?: boolean
}

type PendingConfirm = ConfirmDialogOptions & {
  resolve: (confirmed: boolean) => void
}

/**
 * Promise-based wrapper around the site's ConfirmDialog. Render the returned
 * `dialog` next to the page content and await `confirm({...})` instead of
 * calling the browser's native window.confirm().
 */
export function useConfirmDialog() {
  const [pending, setPending] = useState<PendingConfirm | null>(null)
  const pendingRef = useRef<PendingConfirm | null>(null)

  const confirm = useCallback((options: ConfirmDialogOptions) => {
    return new Promise<boolean>((resolve) => {
      const next: PendingConfirm = { ...options, resolve }
      pendingRef.current = next
      setPending(next)
    })
  }, [])

  const settle = useCallback((confirmed: boolean) => {
    const current = pendingRef.current
    pendingRef.current = null
    setPending(null)
    current?.resolve(confirmed)
  }, [])

  const dialog = (
    <ConfirmDialog
      open={pending !== null}
      onOpenChange={(next) => {
        if (!next) settle(false)
      }}
      title={pending?.title ?? ''}
      desc={pending?.desc ?? ''}
      confirmText={pending?.confirmText}
      cancelBtnText={pending?.cancelBtnText}
      destructive={pending?.destructive}
      handleConfirm={() => settle(true)}
    />
  )

  return { confirm, dialog }
}
