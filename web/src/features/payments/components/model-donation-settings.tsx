import { useQuery } from '@tanstack/react-query'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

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

  return (
    <fieldset
      className='space-y-3 rounded-lg border p-4'
      disabled={props.disabled}
    >
      <label
        className='flex items-center gap-2 font-medium'
        htmlFor={`${id}-enabled`}
      >
        <input
          id={`${id}-enabled`}
          type='checkbox'
          checked={props.value.enabled}
          onChange={(event) =>
            props.onChange({ ...props.value, enabled: event.target.checked })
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
          {providerIDs.map((providerID) => {
            const available = active.find(
              (provider) => provider.id === providerID
            )
            const checked = props.value.providers.includes(providerID)
            return (
              <label
                key={providerID}
                className='flex items-center gap-2 text-sm'
              >
                <input
                  type='checkbox'
                  checked={checked}
                  disabled={!available && !checked}
                  onChange={(event) =>
                    props.onChange({
                      ...props.value,
                      providers: event.target.checked
                        ? [...props.value.providers, providerID]
                        : props.value.providers.filter(
                            (value) => value !== providerID
                          ),
                    })
                  }
                />
                {available?.name || paymentProviderLabel(providerID)}{' '}
                {!available && (
                  <span className='text-muted-foreground'>
                    ({t('Inactive historical selection')})
                  </span>
                )}
              </label>
            )
          })}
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
