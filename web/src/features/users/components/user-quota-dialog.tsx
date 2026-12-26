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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { cn } from '@/lib/utils'

import { adjustUserQuota } from '../api'
import type { QuotaAdjustMode, UserBalanceType } from '../types'

interface UserQuotaDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  userId: number
  currentQuota: number
  currentTokens?: number
  currentRequests?: number
  onSuccess: () => void
}

const BALANCE_TYPES: UserBalanceType[] = ['wallet', 'tokens', 'requests']
const ADJUST_MODES: QuotaAdjustMode[] = ['add', 'subtract', 'override']

export function UserQuotaDialog(props: UserQuotaDialogProps) {
  const { t } = useTranslation()
  const [balanceType, setBalanceType] = useState<UserBalanceType>('wallet')
  const [mode, setMode] = useState<QuotaAdjustMode>('add')
  const [amount, setAmount] = useState('')
  const [loading, setLoading] = useState(false)

  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyLabel = getCurrencyLabel()
  const tokensOnly = currencyMeta.kind === 'tokens'

  const currentBalance = () => {
    if (balanceType === 'tokens') return props.currentTokens ?? 0
    if (balanceType === 'requests') return props.currentRequests ?? 0
    return props.currentQuota
  }

  const amountValue = parseFloat(amount) || 0
  const balanceValue = () => {
    if (balanceType === 'wallet') {
      return mode === 'override'
        ? parseQuotaFromDollars(Math.max(0, amountValue))
        : parseQuotaFromDollars(Math.abs(amountValue))
    }
    return Math.trunc(Math.max(0, amountValue))
  }

  const formatBalanceValue = (value: number) => {
    if (balanceType === 'wallet') return formatQuota(value)
    return value.toLocaleString()
  }

  const getPreviewText = () => {
    const current = currentBalance()
    const val = balanceValue()
    if (mode === 'override') {
      return `${t('Current balance')}: ${formatBalanceValue(current)} → ${formatBalanceValue(val)}`
    }
    const next = mode === 'add' ? current + val : Math.max(0, current - val)
    const sign = mode === 'add' ? '+' : '-'
    return `${t('Current balance')}: ${formatBalanceValue(current)} ${sign} ${formatBalanceValue(val)} = ${formatBalanceValue(next)}`
  }

  const balanceLabel = (type: UserBalanceType) => {
    if (type === 'tokens') return t('Tokens')
    if (type === 'requests') return t('Requests')
    return t('Wallet')
  }

  const unitLabel = () => {
    if (balanceType === 'tokens') return t('Tokens')
    if (balanceType === 'requests') return t('Requests')
    return currencyLabel
  }

  const placeholder = () => {
    if (balanceType === 'tokens') return t('Enter token count')
    if (balanceType === 'requests') return t('Enter request count')
    if (tokensOnly) return t('Enter amount in tokens')
    return t('Enter amount in {{currency}}', { currency: currencyLabel })
  }

  const modeLabel = (value: QuotaAdjustMode) => {
    if (value === 'add') return t('Add')
    if (value === 'subtract') return t('Subtract')
    return t('Override')
  }

  const handleConfirm = async () => {
    const value = balanceValue()
    if (value <= 0 && mode !== 'override') return

    setLoading(true)
    try {
      const result = await adjustUserQuota({
        id: props.userId,
        action: 'add_quota',
        mode,
        value,
        balance_type: balanceType,
      })
      if (result.success) {
        toast.success(t('Quota adjusted successfully'))
        setAmount('')
        setMode('add')
        props.onOpenChange(false)
        props.onSuccess()
      } else {
        toast.error(result.message || t('Failed to adjust quota'))
      }
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to adjust quota'))
    } finally {
      setLoading(false)
    }
  }

  const handleCancel = () => {
    setAmount('')
    setMode('add')
    props.onOpenChange(false)
  }

  const amountStep = balanceType === 'wallet' && !tokensOnly ? 0.000001 : 1

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Adjust Quota')}
      description={t('Select an operation mode and enter the amount')}
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button variant='outline' onClick={handleCancel}>
            {t('Cancel')}
          </Button>
          <Button onClick={() => void handleConfirm()} disabled={loading}>
            {loading ? t('Processing...') : t('Confirm')}
          </Button>
        </>
      }
    >
      <div className='space-y-4'>
        <div className='space-y-2'>
          <Label>{t('Balance type')}</Label>
          <div className='flex flex-wrap gap-1'>
            {BALANCE_TYPES.map((type) => (
              <Button
                key={type}
                type='button'
                variant='outline'
                size='sm'
                className={cn(
                  balanceType === type &&
                    'bg-primary text-primary-foreground hover:bg-primary/90 hover:text-primary-foreground'
                )}
                onClick={() => {
                  setBalanceType(type)
                  setAmount('')
                }}
              >
                {balanceLabel(type)}
              </Button>
            ))}
          </div>
        </div>

        <div className='text-muted-foreground text-sm'>{getPreviewText()}</div>

        <div className='space-y-2'>
          <Label>{t('Mode')}</Label>
          <div className='flex gap-1'>
            {ADJUST_MODES.map((m) => (
              <Button
                key={m}
                type='button'
                variant='outline'
                size='sm'
                className={cn(
                  mode === m &&
                    'bg-primary text-primary-foreground hover:bg-primary/90 hover:text-primary-foreground'
                )}
                onClick={() => {
                  setMode(m)
                  setAmount('')
                }}
              >
                {modeLabel(m)}
              </Button>
            ))}
          </div>
        </div>

        <div className='space-y-2'>
          <Label>
            {t('Amount')} ({unitLabel()})
          </Label>
          <Input
            type='number'
            step={amountStep}
            min={mode === 'override' ? 0 : undefined}
            placeholder={placeholder()}
            value={amount}
            onChange={(e) => setAmount(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') void handleConfirm()
            }}
          />
        </div>
      </div>
    </Dialog>
  )
}
