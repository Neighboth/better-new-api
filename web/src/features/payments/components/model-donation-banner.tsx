import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { getModelDonationInfo } from '../api'
import { VerifiedPaymentDialog } from './verified-payment-dialog'

interface ModelDonationBannerProps {
  modelId: number
  onRequireLogin?: () => void
}

export function ModelDonationBanner(props: ModelDonationBannerProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['payments', 'model', props.modelId],
    queryFn: () => getModelDonationInfo(props.modelId),
    enabled: props.modelId > 0,
    retry: false,
  })
  const info = query.data
  if (!info?.enabled || query.isError) return null
  const available = info.providers.some((provider) => provider.available)

  return (
    <>
      <aside className='bg-muted/30 flex flex-col gap-3 rounded-lg border p-4 sm:flex-row sm:items-center sm:justify-between'>
        <div className='min-w-0'>
          <p className='font-medium'>{t('Help us keep this model active')}</p>
          {!available && (
            <p className='text-muted-foreground text-sm'>
              {t('No active payment provider is available')}
            </p>
          )}
        </div>
        <Button
          type='button'
          className='shrink-0 sm:ml-auto'
          disabled={!available}
          onClick={() => setOpen(true)}
        >
          {t('Donate')}
        </Button>
      </aside>

      <VerifiedPaymentDialog
        key={props.modelId}
        open={open}
        onOpenChange={setOpen}
        providers={info.providers}
        purpose='model_donation'
        modelId={props.modelId}
        donationInfo={info}
      />
    </>
  )
}
