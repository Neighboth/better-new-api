import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { getPaymentProviders } from '../api'
import { VerifiedPaymentDialog } from './verified-payment-dialog'

export function VerifiedWalletPayments(props: { onSuccess: () => void }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['payments', 'providers'],
    queryFn: () => getPaymentProviders(),
    retry: false,
  })
  if (query.isPending) {
    return <p role='status'>{t('Loading payment providers...')}</p>
  }
  if (query.isError) {
    return (
      <div role='alert'>
        {t('Payment providers could not be loaded')}{' '}
        <Button
          type='button'
          variant='outline'
          onClick={() => void query.refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }
  if (!query.data.length) return null

  return (
    <div className='mt-4 space-y-3 rounded-lg border p-4'>
      <h3 className='font-medium'>{t('Additional payment providers')}</h3>
      <p className='text-muted-foreground text-sm'>
        {query.data.map((provider) => provider.name).join(' · ')}
      </p>
      <Button
        type='button'
        variant='outline'
        disabled={!query.data.some((provider) => provider.available)}
        onClick={() => setOpen(true)}
      >
        {t('Add wallet funds')}
      </Button>
      <VerifiedPaymentDialog
        open={open}
        onOpenChange={setOpen}
        providers={query.data}
        purpose='wallet_topup'
        onSuccess={props.onSuccess}
      />
    </div>
  )
}
