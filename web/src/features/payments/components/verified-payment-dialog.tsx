import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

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
import { getTopupInfo } from '@/features/wallet/api'
import { CryptoPaymentDialog } from '@/features/wallet/components/dialogs/crypto-payment-dialog'
import { useAuthStore } from '@/stores/auth-store'

import {
  createPaymentOrder,
  getPaymentOrderByRequest,
  PaymentRequestError,
} from '../api'
import { submitLegacyCheckout } from '../lib/payment-checkout'
import {
  paymentRecoveryKey,
  readPaymentRecovery,
} from '../lib/payment-recovery'
import {
  paymentFormSchema,
  validProviderAmount,
} from '../lib/payment-validation'
import type {
  PaymentOrder,
  PaymentOrderInput,
  PaymentProvider,
  PaymentProviderID,
  PaymentPurpose,
} from '../types'
import { PaymentOrderStatus } from './payment-order-status'

interface VerifiedPaymentDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  providers: PaymentProvider[]
  purpose: PaymentPurpose
  modelId?: number
  onSuccess?: () => void
}

export function VerifiedPaymentDialog(props: VerifiedPaymentDialogProps) {
  const owner = useAuthStore((state) => state.auth.user?.id)
  if (!owner) return null
  const scope = paymentRecoveryKey(owner, props.purpose, props.modelId ?? 0)
  return <ScopedPaymentDialog key={scope} {...props} scope={scope} />
}

function ScopedPaymentDialog(
  props: VerifiedPaymentDialogProps & { scope: string }
) {
  const { t } = useTranslation()
  const amountId = useId()
  const [order, setOrder] = useState<PaymentOrder | null>(null)
  const [uncertain, setUncertain] = useState(false)
  const [storageFailed, setStorageFailed] = useState(false)
  const [cryptoOpen, setCryptoOpen] = useState(false)
  const [recoveryID, setRecoveryID] = useState(() => {
    try {
      return readPaymentRecovery(props.scope)
    } catch {
      return 'unavailable'
    }
  })
  const request = useRef<PaymentOrderInput | null>(null)
  const recovery = useQuery({
    queryKey: ['payments', 'request', props.scope, recoveryID],
    queryFn: () => {
      if (!recoveryID || recoveryID === 'unavailable') {
        throw new PaymentRequestError()
      }
      return getPaymentOrderByRequest(recoveryID)
    },
    enabled: props.open && !!recoveryID && recoveryID !== 'unavailable',
    retry: false,
    refetchOnWindowFocus: false,
  })
  const first = props.providers.find((provider) => provider.available)
  const form = useForm<{ provider: PaymentProviderID; amount: string }>({
    resolver: zodResolver(paymentFormSchema(props.providers)),
    defaultValues: {
      provider: first?.id ?? 'nowpayments',
      amount: first?.minimum_usd ?? '',
    },
  })
  const providerID = form.watch('provider')
  const amount = form.watch('amount')
  const selected = props.providers.find(
    (provider) => provider.id === providerID
  )
  const manual = providerID === 'crypto' && props.purpose === 'model_donation'
  const topupInfoQuery = useQuery({
    queryKey: ['wallet', 'topup-info', 'donation-crypto', props.scope],
    queryFn: getTopupInfo,
    enabled: props.open && manual && !recoveryID && !order,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const info = topupInfoQuery.data?.success ? topupInfoQuery.data.data : null
  const wallets = (info?.crypto_wallets ?? []).filter(
    (wallet) =>
      wallet.id &&
      wallet.address?.trim() &&
      wallet.network?.trim() &&
      (wallet.min_deposit ?? 0) >= 0
  )
  const eligible = wallets.filter(
    (wallet) => Number(amount) >= (wallet.min_deposit ?? 0)
  )
  const networkMinimum = Math.min(
    ...wallets.map((wallet) => wallet.min_deposit ?? 0)
  )
  const manualBlocked =
    manual &&
    (topupInfoQuery.isFetching || topupInfoQuery.isError || !eligible.length)
  const mutation = useMutation({
    mutationFn: createPaymentOrder,
    retry: false,
    onSuccess: (result) => {
      setOrder(result)
      setUncertain(false)
      submitLegacyCheckout(result)
    },
    onError: (error) => {
      const ambiguous = error instanceof PaymentRequestError && error.uncertain
      setUncertain(ambiguous)
      if (!ambiguous) {
        try {
          localStorage.removeItem(props.scope)
        } catch {
          setStorageFailed(true)
        }
      }
    },
  })

  const submit = form.handleSubmit((value) => {
    if (mutation.isPending || manualBlocked) return
    // Another tab or a previous mount may already have submitted. Recover using
    // read-only GET; a missing response is never permission to mint an invoice.
    try {
      const pending = readPaymentRecovery(props.scope)
      if (pending) {
        setRecoveryID(pending)
        return
      }
    } catch {
      setStorageFailed(true)
      return
    }
    if (value.provider === 'crypto') {
      if (manual && props.modelId) setCryptoOpen(true)
      return
    }
    if (!uncertain || !request.current) {
      request.current = {
        provider: value.provider as PaymentOrderInput['provider'],
        amount_usd: value.amount,
        purpose: props.purpose,
        model_id: props.modelId ?? 0,
        request_id: crypto.randomUUID(),
      }
    }
    try {
      localStorage.setItem(props.scope, request.current.request_id)
    } catch {
      setStorageFailed(true)
      return
    }
    mutation.mutate(request.current)
  })

  const currentOrder = order ?? recovery.data
  const activeProvider = currentOrder?.provider ?? providerID
  let description = t(
    'Only a verified provider callback can confirm payment. Returning from checkout is not payment confirmation.'
  )
  if (activeProvider === 'crypto') {
    description = t(
      'Crypto donations are recorded only after the transaction hash is reviewed and approved. They never add wallet balance.'
    )
  } else if (
    activeProvider === 'direct_link' ||
    activeProvider?.startsWith('direct:') ||
    activeProvider === 'shopier'
  ) {
    description = t(
      'Keep your receipt. The merchant must verify the amount and model reference manually.'
    )
  }
  const startNew = () => {
    try {
      localStorage.removeItem(props.scope)
    } catch {
      setStorageFailed(true)
      return
    }
    request.current = null
    setOrder(null)
    setRecoveryID(null)
    setUncertain(false)
    mutation.reset()
    form.reset({
      provider: first?.id ?? 'nowpayments',
      amount: first?.minimum_usd ?? '',
    })
  }
  if (currentOrder?.provider === 'nowpayments' && currentOrder.pay_address) {
    return (
      <CryptoPaymentDialog
        key={currentOrder.id}
        open={props.open}
        onOpenChange={props.onOpenChange}
        verifiedOrder={currentOrder}
        onSuccess={props.onSuccess}
        onStartNew={startNew}
      />
    )
  }

  return (
    <>
      <Dialog
        open={props.open && !cryptoOpen}
        onOpenChange={props.onOpenChange}
      >
        <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>
              {props.purpose === 'model_donation'
                ? t('Donate to this model')
                : t('Add wallet funds')}
            </DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {currentOrder && (
            <PaymentOrderStatus
              key={currentOrder.id}
              order={currentOrder}
              active={props.open}
              onSuccess={props.onSuccess}
              onStartNew={startNew}
            />
          )}
          {!currentOrder && (recoveryID || storageFailed) && (
            <div className='space-y-3'>
              <p role='alert'>
                {t(
                  'Recovering a previous payment request. Do not start another payment. If recovery fails, contact support with this reference.'
                )}
              </p>
              {recoveryID && recoveryID !== 'unavailable' && (
                <>
                  <p className='font-mono break-all'>{recoveryID}</p>
                  <Button
                    type='button'
                    disabled={recovery.isFetching}
                    onClick={() => void recovery.refetch()}
                  >
                    {t('Refresh payment status')}
                  </Button>
                </>
              )}
            </div>
          )}
          {!currentOrder && !recoveryID && !storageFailed && (
            <form onSubmit={submit} className='space-y-4'>
              {props.purpose === 'model_donation' && (
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'This payment supports the model and does not add wallet balance or a subscription.'
                  )}
                </p>
              )}
              <fieldset
                disabled={mutation.isPending || uncertain}
                className='space-y-2'
              >
                <legend className='mb-2 text-sm font-medium'>
                  {t('Payment provider')}
                </legend>
                {props.providers.map((provider) => (
                  <Button
                    key={provider.id}
                    type='button'
                    variant={provider.id === providerID ? 'default' : 'outline'}
                    aria-pressed={provider.id === providerID}
                    disabled={!provider.available}
                    onClick={() => {
                      if (
                        props.purpose === 'model_donation' &&
                        (provider.id === 'direct_link' ||
                          provider.id.startsWith('direct:')) &&
                        provider.checkout_url
                      ) {
                        const target = new URL(provider.checkout_url)
                        if (
                          target.protocol === 'https:' &&
                          !target.username &&
                          !target.password
                        ) {
                          window.open(
                            target.href,
                            '_blank',
                            'noopener,noreferrer'
                          )
                        }
                        return
                      }
                      form.setValue('provider', provider.id)
                      form.setValue('amount', provider.minimum_usd)
                      mutation.reset()
                    }}
                    className='mr-2 mb-2 h-auto whitespace-normal'
                  >
                    {provider.name}
                    {provider.environment === 'sandbox'
                      ? ` (${t('Sandbox')})`
                      : ''}
                    {!provider.available ? ` (${t('Unavailable')})` : ''}
                  </Button>
                ))}
                <Label htmlFor={amountId}>{t('Amount (USD)')}</Label>
                <Input
                  id={amountId}
                  inputMode='decimal'
                  readOnly={Boolean(
                    selected && selected.minimum_usd === selected.maximum_usd
                  )}
                  aria-invalid={!!form.formState.errors.amount}
                  {...form.register('amount')}
                />
                {selected && (
                  <p className='text-muted-foreground text-xs'>
                    {t('Allowed amount: {{minimum}}–{{maximum}} USD', {
                      minimum: selected.minimum_usd,
                      maximum: selected.maximum_usd,
                    })}{' '}
                    · {selected.pay_currency} {selected.network}
                  </p>
                )}
              </fieldset>
              {manual && topupInfoQuery.isFetching && (
                <p role='status'>{t('Loading...')}</p>
              )}
              {manualBlocked && !topupInfoQuery.isFetching && (
                <div role='alert'>
                  {wallets.length && !topupInfoQuery.isError ? (
                    <p>
                      {t('Minimum amount (USD)')}:{' '}
                      {(Math.ceil(networkMinimum * 100) / 100).toFixed(2)}
                    </p>
                  ) : (
                    <>
                      <p>{t('Payment request could not be completed')}</p>
                      <Button
                        type='button'
                        variant='outline'
                        onClick={() => void topupInfoQuery.refetch()}
                      >
                        {t('Retry')}
                      </Button>
                    </>
                  )}
                </div>
              )}
              {form.formState.errors.amount && (
                <p role='alert'>
                  {t('Enter an exact USD amount within the provider limits')}
                </p>
              )}
              {mutation.isError && (
                <p role='alert'>
                  {uncertain
                    ? t(
                        'The result is uncertain. Retry only this same request; do not start another payment.'
                      )
                    : t('Payment request could not be completed')}
                </p>
              )}
              <div className='flex justify-end gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => props.onOpenChange(false)}
                >
                  {t('Cancel')}
                </Button>
                {uncertain ? (
                  <Button
                    type='button'
                    disabled={mutation.isPending}
                    onClick={() =>
                      request.current && mutation.mutate(request.current)
                    }
                  >
                    {t('Retry same payment request')}
                  </Button>
                ) : (
                  <Button
                    type='submit'
                    disabled={
                      mutation.isPending ||
                      manualBlocked ||
                      !validProviderAmount(amount, selected)
                    }
                  >
                    {t('Continue to payment')}
                  </Button>
                )}
              </div>
            </form>
          )}
        </DialogContent>
      </Dialog>
      {props.purpose === 'model_donation' && props.modelId ? (
        <CryptoPaymentDialog
          open={cryptoOpen && props.open}
          onOpenChange={setCryptoOpen}
          topupInfo={info ? { ...info, crypto_wallets: eligible } : null}
          topupAmount={Number(amount)}
          donation={{
            modelId: props.modelId,
            noticeDescription: description,
            submittedMessage: t(
              'Crypto donation notice submitted. It will be recorded after review and never adds wallet balance.'
            ),
          }}
        />
      ) : null}
    </>
  )
}
