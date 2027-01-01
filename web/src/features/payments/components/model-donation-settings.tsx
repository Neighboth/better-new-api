import { useQuery } from '@tanstack/react-query'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import { getPaymentProviders } from '../api'
import {
  paymentProviderLabel,
  type ModelDonationValue,
  type PaymentProviderID,
} from '../types'

interface ModelDonationSettingsProps {
  value: ModelDonationValue
  onChange: (value: ModelDonationValue) => void
  disabled?: boolean
}

export function ModelDonationSettings(props: ModelDonationSettingsProps) {
  const { t } = useTranslation()
  const id = useId()
  const query = useQuery({
    queryKey: ['payments', 'providers', 'model_donation'],
    queryFn: () => getPaymentProviders('model_donation'),
    retry: false,
  })
  const active = query.data?.filter((provider) => provider.available) ?? []
  const providerIDs = [
    ...new Set<PaymentProviderID>([
      ...active.map((provider) => provider.id),
      ...props.value.providers,
    ]),
  ]
  const options = providerIDs.map((providerID) => {
    const available = active.find((provider) => provider.id === providerID)
    let label = available?.name || paymentProviderLabel(providerID)
    if (!available) {
      label = `${label} (${t('Inactive historical selection')})`
    } else if (
      active.some(
        (provider) => provider.id !== providerID && provider.name === label
      )
    ) {
      label = `${label} · ${providerID}`
    }
    return { value: providerID, label }
  })

  return (
    <fieldset className='space-y-3' disabled={props.disabled}>
      <label
        className='flex items-center gap-2 font-medium'
        htmlFor={`${id}-enabled`}
      >
        <Switch
          id={`${id}-enabled`}
          checked={props.value.enabled}
          onCheckedChange={(checked) =>
            props.onChange({ ...props.value, enabled: checked })
          }
        />
        {t('Request donations')}
      </label>
      {props.value.enabled && (
        <>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Choose one or more active payment providers. Inactive historical selections cannot accept new donations.'
            )}
          </p>
          {query.isPending && (
            <p role='status'>{t('Loading payment providers...')}</p>
          )}
          {query.isError && (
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
          )}
          <div className='space-y-1.5'>
            <Label id={`${id}-providers-label`} htmlFor={`${id}-providers`}>
              {t('Donation payment methods')}
            </Label>
            <MultiSelect
              id={`${id}-providers`}
              aria-labelledby={`${id}-providers-label`}
              options={options}
              selected={props.value.providers}
              onChange={(providers) =>
                props.onChange({
                  ...props.value,
                  providers: providers.filter(
                    (value): value is PaymentProviderID =>
                      providerIDs.includes(value as PaymentProviderID)
                  ),
                })
              }
              disabled={props.disabled || query.isPending}
              placeholder={t('Select payment methods')}
            />
          </div>
          {!query.isPending && active.length === 0 && (
            <p className='text-muted-foreground text-sm'>
              {t('No active payment provider is available')}
            </p>
          )}
        </>
      )}
    </fieldset>
  )
}
