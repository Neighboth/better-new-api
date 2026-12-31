import { useQuery } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useAuthStore } from '@/stores/auth-store'

import { getPaymentOrder } from '../api'
import {
  isTerminalPayment,
  safePaymentCheckout,
} from '../lib/payment-validation'
import { paymentProviderLabel, type PaymentOrder } from '../types'

interface PaymentOrderStatusProps {
  order: PaymentOrder
  active: boolean
  onSuccess?: () => void
  onStartNew?: () => void
}

export function PaymentOrderStatus(props: PaymentOrderStatusProps) {
  const { t } = useTranslation()
  const owner = useAuthStore((state) => state.auth.user?.id)
  const startedAt = useRef(Date.now())
  const notified = useRef(false)
  const query = useQuery({
    queryKey: ['payments', 'order', owner, props.order.id],
    queryFn: () => getPaymentOrder(props.order.id),
    initialData: props.order,
    enabled: props.active,
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: (current) => {
      const status = current.state.data?.status
      if (
        current.state.error ||
        Date.now() - startedAt.current > 30 * 60 * 1000
      ) {
        return false
      }
      if (status && isTerminalPayment(status)) return false
      return 5000
    },
  })
  const order = query.data
  const checkout = safePaymentCheckout(order.checkout_url, order.provider)
  const epay = order.provider.startsWith('epay:')
  const postCheckout = epay || order.provider === 'shopier'
  const payable =
    !isTerminalPayment(order.status) && order.status !== 'creating'
  const onSuccess = props.onSuccess

  useEffect(() => {
    if (
      order.status === 'paid' &&
      order.environment === 'production' &&
      !notified.current
    ) {
      notified.current = true
      onSuccess?.()
    }
  }, [order.status, order.environment, onSuccess])

  let status = t('Payment pending')
  if (order.status === 'paid') {
    status = t('Payment confirmed')
  } else if (
    order.status === 'partially_paid' ||
    order.status === 'UNDERPAID'
  ) {
    status = t('Payment partially received')
  } else if (
    ['failed', 'expired', 'EXPIRED', 'cancelled'].includes(order.status)
  ) {
    status = t('Payment failed or expired')
  } else if (order.status === 'refund_review') {
    status = t('Refund requires review')
  } else if (
    order.status === 'creation_unknown' ||
    order.status === 'creating'
  ) {
    status = t(
      'Payment creation is uncertain. Do not pay or create another order; contact support with this reference.'
    )
  }

  return (
    <div className='min-w-0 space-y-4'>
      <p role='status' className='font-medium'>
        {status}
      </p>
      {order.environment === 'sandbox' && (
        <p className='text-amber-600'>
          {t('Sandbox payment: no real balance or donation will be credited.')}
        </p>
      )}
      {order.purpose === 'model_donation' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'This payment supports the model and does not add wallet balance or a subscription.'
          )}
        </p>
      )}
      <dl className='space-y-2 text-sm'>
        <dt>{t('Payment provider')}</dt>
        <dd>{paymentProviderLabel(order.provider)}</dd>
        <dt>{t('Amount (USD)')}</dt>
        <dd>{order.amount_usd} USD</dd>
        {(epay || order.pay_currency !== 'USD') &&
          checkout &&
          order.pay_amount && (
            <>
              <dt>
                {epay
                  ? t('Payment amount (merchant currency)')
                  : t('Payment amount')}
              </dt>
              <dd>
                {epay
                  ? order.pay_amount
                  : `${order.pay_amount} ${order.pay_currency}`}
              </dd>
            </>
          )}
        <dt>{t('Payment reference')}</dt>
        <dd className='font-mono break-all'>{order.id}</dd>
      </dl>
      {order.review_required && (
        <p role='note' className='text-sm text-amber-600'>
          {t(
            'Payment needs review. Only verified received funds are accounted for.'
          )}
        </p>
      )}
      {order.status === 'pending' &&
        postCheckout &&
        order.provider_status !== 'review_required' &&
        checkout &&
        order.checkout_params && (
          <form
            action={checkout}
            method='POST'
            target='_blank'
            rel='noopener noreferrer'
            className='space-y-2'
          >
            {Object.entries(order.checkout_params).map(([name, value]) => (
              <input key={name} type='hidden' name={name} value={value} />
            ))}
            <Button type='submit'>{t('Continue to payment')}</Button>
          </form>
        )}
      {payable && checkout && !postCheckout && !order.checkout_params && (
        <a
          href={checkout}
          target='_blank'
          rel='noopener noreferrer'
          className='text-primary inline-block underline'
        >
          {t('Go to Payment Page')}
        </a>
      )}
      {payable && order.pay_address && !checkout && (
        <div className='space-y-3 rounded-lg border p-4'>
          <p>
            {t('Send exactly {{amount}} {{currency}} on {{network}}', {
              amount: order.pay_amount,
              currency: order.pay_currency,
              network: order.network || order.pay_currency,
            })}
          </p>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Use only this currency and network. Payment status updates after a verified provider callback.'
            )}
          </p>
          <p className='font-mono text-sm break-all'>{order.pay_address}</p>
          <div className='w-fit bg-white p-3'>
            <QRCodeSVG
              value={order.pay_address}
              size={144}
              title={t('Transfer Address')}
            />
          </div>
          {order.pay_extra_id && (
            <p className='break-all'>
              {t('Required payment memo')}: <code>{order.pay_extra_id}</code>
            </p>
          )}
        </div>
      )}
      {query.isError && (
        <p role='alert'>
          {t(
            'Payment status could not be refreshed. Do not create another order.'
          )}
        </p>
      )}
      <Button
        type='button'
        variant='outline'
        onClick={() => void query.refetch()}
        disabled={query.isFetching}
      >
        {t('Refresh payment status')}
      </Button>
      {props.onStartNew &&
        (order.provider === 'direct_link' ||
          order.provider.startsWith('direct:') ||
          order.provider_status === 'review_required' ||
          ['paid', 'failed', 'expired', 'EXPIRED', 'cancelled'].includes(
            order.status
          )) && (
          <Button type='button' variant='outline' onClick={props.onStartNew}>
            {t('Start another payment')}
          </Button>
        )}
    </div>
  )
}
