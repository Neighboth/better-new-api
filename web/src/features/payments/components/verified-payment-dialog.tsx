import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { CryptoPaymentDialog } from '@/features/wallet/components/dialogs/crypto-payment-dialog'
import { PaymentConfirmDialog } from '@/features/wallet/components/dialogs/payment-confirm-dialog'
import { RechargeFormCard } from '@/features/wallet/components/recharge-form-card'
import {
  generatePresetAmounts,
  mergePresetAmounts,
} from '@/features/wallet/lib'
import type { TopupInfo, PaymentMethod } from '@/features/wallet/types'
import { useAuthStore } from '@/stores/auth-store'

import {
  createPaymentOrder,
  getModelDonationInfo,
  getPaymentOrderByRequest,
  PaymentRequestError,
} from '../api'
import { submitLegacyCheckout } from '../lib/payment-checkout'
import {
  paymentRecoveryKey,
  readPaymentRecovery,
} from '../lib/payment-recovery'
import {
  safePaymentCheckout,
  validProviderAmount,
} from '../lib/payment-validation'
import type {
  ModelDonationInfo,
  PaymentOrder,
  PaymentOrderInput,
  PaymentProvider,
  PaymentPurpose,
} from '../types'

interface VerifiedPaymentDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  providers: PaymentProvider[]
  purpose: PaymentPurpose
  modelId?: number
  donationInfo?: ModelDonationInfo
  onSuccess?: () => void
}

export function VerifiedPaymentDialog(props: VerifiedPaymentDialogProps) {
  const owner = useAuthStore((s) => s.auth.user?.id) ?? 0
  if (!props.open) return null
  return (
    <DonationPaymentSession
      key={paymentRecoveryKey(owner, props.purpose, props.modelId ?? 0)}
      {...props}
      owner={owner}
    />
  )
}

function DonationPaymentSession(
  props: VerifiedPaymentDialogProps & { owner: number }
) {
  const { t } = useTranslation()
  const owner = props.owner
  const infoQuery = useQuery({
    queryKey: ['payments', 'model', props.modelId],
    queryFn: () => getModelDonationInfo(props.modelId ?? 0),
    enabled: props.open && !props.donationInfo && !!props.modelId,
    retry: false,
  })
  const info = props.donationInfo ?? infoQuery.data
  const available = props.providers.filter((p) => p.available)
  const minimum =
    info?.minimum_usd ??
    Math.min(...available.map((p) => Number(p.minimum_usd)))
  const presets = info?.amount_options?.length
    ? mergePresetAmounts(info.amount_options, {})
    : generatePresetAmounts(Number.isFinite(minimum) ? minimum : 1)
  const [amount, setAmount] = useState(() => presets[0]?.value ?? minimum)
  const initialized = useRef(Boolean(info) || !props.modelId)
  useEffect(() => {
    if (info && !initialized.current) {
      setAmount(presets[0]?.value ?? minimum)
      initialized.current = true
    }
  }, [info, presets, minimum])
  const [selected, setSelected] = useState<PaymentProvider | null>(null)
  const [confirm, setConfirm] = useState(false)
  const [cryptoOpen, setCryptoOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [error, setError] = useState(false)
  const request = useRef<PaymentOrderInput | null>(null)
  const scope = paymentRecoveryKey(owner, props.purpose, props.modelId ?? 0)
  const [recovery] = useState(() => {
    try {
      return { id: readPaymentRecovery(scope), blocked: false }
    } catch {
      return { id: null, blocked: true }
    }
  })
  const [uncertain, setUncertain] = useState(Boolean(recovery.id))
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  const methods: PaymentMethod[] = props.providers.map((p) => ({
    type: p.id,
    name: p.name,
    icon: p.icon,
    description: p.description,
    available: p.available,
    min_topup: Number(p.minimum_usd),
    max_topup: Number(p.maximum_usd),
    fixed_amount:
      p.minimum_usd === p.maximum_usd ? Number(p.minimum_usd) : undefined,
  }))
  const topupInfo: TopupInfo = {
    enable_online_topup: true,
    enable_stripe_topup: false,
    enable_redemption: false,
    pay_methods: methods,
    min_topup: Number.isFinite(minimum) ? minimum : 1,
    stripe_min_topup: 0,
    amount_options: info?.amount_options ?? [],
    discount: {},
    crypto_wallets: (info?.crypto_wallets ?? []).filter(
      (wallet) => !wallet.min_deposit || amount >= wallet.min_deposit
    ),
  }
  const finishCheckout = (order: PaymentOrder) => {
    if (!mounted.current) return
    if (order.status === 'paid') {
      localStorage.removeItem(scope)
      toast.success(t('Payment confirmed'))
      props.onSuccess?.()
      props.onOpenChange(false)
      return
    }
    const url = safePaymentCheckout(order.checkout_url, order.provider)
    if (order.status !== 'pending' || !url) throw new PaymentRequestError(true)
    if (!submitLegacyCheckout(order)) {
      window.open(url, '_blank', 'noopener,noreferrer')
    }
    localStorage.removeItem(scope)
    request.current = null
    setConfirm(false)
    setError(false)
    toast.success(t('Redirecting to payment'))
    props.onOpenChange(false)
  }
  const mutation = useMutation({
    mutationFn: async () => {
      if (recovery.blocked) throw new PaymentRequestError(true)
      const existing = readPaymentRecovery(scope)
      if (existing && !request.current) {
        return getPaymentOrderByRequest(existing)
      }
      if (!request.current) {
        if (!selected || !validProviderAmount(amount.toFixed(2), selected)) {
          throw new PaymentRequestError()
        }
        request.current = {
          provider: selected.id,
          purpose: props.purpose,
          model_id: props.modelId ?? 0,
          amount_usd: amount.toFixed(2),
          request_id: crypto.randomUUID(),
          email: owner ? undefined : email.trim(),
        }
        try {
          localStorage.setItem(scope, request.current.request_id)
        } catch {
          request.current = null
          throw new PaymentRequestError(true)
        }
      }
      return createPaymentOrder(request.current)
    },
    retry: false,
    onSuccess: (order) => {
      if (!mounted.current) return
      try {
        finishCheckout(order)
      } catch {
        setError(true)
        setUncertain(true)
        setConfirm(false)
      }
    },
    onError: (err) => {
      if (!mounted.current) return
      setConfirm(false)
      setError(true)
      const ambiguous =
        !(err instanceof PaymentRequestError) ||
        err.uncertain ||
        Boolean(recovery.id)
      setUncertain(ambiguous)
      if (!ambiguous) {
        localStorage.removeItem(scope)
        request.current = null
      }
    },
  })
  const paymentMethod = methods.find((m) => m.type === selected?.id)
  return (
    <>
      <Dialog
        open={props.open && !cryptoOpen}
        onOpenChange={(open) => {
          if (!mutation.isPending) props.onOpenChange(open)
        }}
      >
        <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-2xl'>
          <DialogHeader className='sr-only'>
            <DialogTitle>{t('Donate to this model')}</DialogTitle>
            <DialogDescription>
              {t('Choose an amount and payment method')}
            </DialogDescription>
          </DialogHeader>
          {infoQuery.isError && !info && (
            <div role='alert'>
              {t('Payment providers could not be loaded')}{' '}
              <Button
                variant='outline'
                onClick={() => void infoQuery.refetch()}
              >
                {t('Retry')}
              </Button>
            </div>
          )}
          <fieldset
            disabled={
              mutation.isPending ||
              uncertain ||
              recovery.blocked ||
              (!props.donationInfo && !!props.modelId && !info)
            }
            className='min-w-0 space-y-4'
          >
            <RechargeFormCard
              donationMode
              topupInfo={topupInfo}
              presetAmounts={presets}
              selectedPreset={
                presets.some((p) => p.value === amount) ? amount : null
              }
              onSelectPreset={(preset) => setAmount(preset.value)}
              topupAmount={amount}
              onTopupAmountChange={setAmount}
              paymentAmount={amount}
              calculating={false}
              onPaymentMethodSelect={(method) => {
                const provider = available.find((p) => p.id === method.type)
                if (!provider) return
                if (provider.minimum_usd === provider.maximum_usd) {
                  setAmount(Number(provider.minimum_usd))
                }
                setSelected(provider)
                setConfirm(true)
              }}
              paymentLoading={
                mutation.isPending ? (selected?.id ?? null) : null
              }
              redemptionCode=''
              onRedemptionCodeChange={() => {}}
              onRedeem={() => {}}
              redeeming={false}
            />
            {!owner && (
              <div className='space-y-2'>
                <Label htmlFor='donation-email'>
                  {t('Email for payment receipt')}
                </Label>
                <Input
                  id='donation-email'
                  type='email'
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  autoComplete='email'
                />
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Some payment methods require an email address. You can donate without an account.'
                  )}
                </p>
              </div>
            )}
          </fieldset>
          {(error || uncertain || recovery.blocked) && (
            <div role='alert' className='space-y-2 text-sm'>
              <p>
                {recovery.blocked
                  ? t('Do not start another payment')
                  : t('Payment request could not be completed')}
              </p>
              {!recovery.blocked && uncertain && (
                <Button
                  variant='outline'
                  disabled={mutation.isPending}
                  onClick={() => mutation.mutate()}
                >
                  {t('Check payment')}
                </Button>
              )}
            </div>
          )}
        </DialogContent>
      </Dialog>
      <PaymentConfirmDialog
        donation
        open={confirm}
        onOpenChange={setConfirm}
        topupAmount={amount}
        paymentAmount={amount}
        paymentMethod={paymentMethod}
        calculating={false}
        processing={mutation.isPending}
        onConfirm={() => {
          if (selected?.id === 'crypto') {
            setConfirm(false)
            setCryptoOpen(true)
            return
          }
          mutation.mutate()
        }}
      />
      <CryptoPaymentDialog
        open={cryptoOpen}
        onOpenChange={(open) => {
          setCryptoOpen(open)
          if (!open) props.onOpenChange(false)
        }}
        topupInfo={topupInfo}
        topupAmount={amount}
        onSuccess={props.onSuccess}
        donation={{
          modelId: props.modelId ?? 0,
          noticeDescription: t('Submit your transfer receipt for review'),
          submittedMessage: t('Donation notice pending review'),
        }}
      />
    </>
  )
}
