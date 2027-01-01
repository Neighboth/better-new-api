import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  getOfficialStatusComponents,
  getOfficialStatusProviders,
} from '@/features/pricing/lib/model-status'

export function ModelStatusFields(props: {
  provider: string
  component: string
  onProviderChange: (provider: string) => void
  onComponentChange: (component: string) => void
}) {
  const { t } = useTranslation()
  const providersQuery = useQuery({
    queryKey: ['official-status-providers'],
    queryFn: getOfficialStatusProviders,
    staleTime: 60 * 60 * 1000,
  })
  const componentsQuery = useQuery({
    queryKey: ['official-status-components', props.provider],
    queryFn: () => getOfficialStatusComponents(props.provider),
    enabled: Boolean(props.provider),
    staleTime: 5 * 60 * 1000,
  })

  const clearComponent = props.onComponentChange
  useEffect(() => {
    if (!props.component || !componentsQuery.data) return
    if (
      !componentsQuery.data.some(
        (component) => component.id === props.component
      )
    ) {
      clearComponent('')
    }
  }, [componentsQuery.data, props.component, clearComponent])

  return (
    <div className='grid gap-3 rounded-lg border p-3 sm:grid-cols-2'>
      <label className='space-y-1.5 text-xs font-medium'>
        <span>{t('Official status provider')}</span>
        <Select
          value={props.provider || '__none'}
          onValueChange={(value) =>
            props.onProviderChange(value === '__none' ? '' : (value ?? ''))
          }
        >
          <SelectTrigger
            className='w-full'
            aria-label={t('Official status provider')}
          >
            <SelectValue>
              {props.provider
                ? (providersQuery.data?.find(
                    (provider) => provider.id === props.provider
                  )?.name ?? props.provider)
                : t('No official status')}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value='__none'>{t('No official status')}</SelectItem>
            {providersQuery.data?.map((provider) => (
              <SelectItem key={provider.id} value={provider.id}>
                {provider.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <span className='text-muted-foreground block font-normal'>
          {t(
            'Only built-in status providers are allowed; arbitrary status URLs are not fetched.'
          )}
        </span>
      </label>

      <label className='space-y-1.5 text-xs font-medium'>
        <span>{t('Published component')}</span>
        <Select
          value={props.component || '__none'}
          disabled={!props.provider || componentsQuery.isLoading}
          onValueChange={(value) =>
            props.onComponentChange(value === '__none' ? '' : (value ?? ''))
          }
        >
          <SelectTrigger
            className='w-full'
            aria-label={t('Published component')}
          >
            <SelectValue>
              {props.component
                ? (componentsQuery.data?.find(
                    (component) => component.id === props.component
                  )?.name ?? props.component)
                : t('Select a component')}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value='__none'>
              {componentsQuery.isLoading
                ? t('Loading components...')
                : t('Select a component')}
            </SelectItem>
            {componentsQuery.data?.map((component) => (
              <SelectItem key={component.id} value={component.id}>
                {component.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {componentsQuery.isError && (
          <span className='text-destructive block font-normal'>
            {t('Published components could not be loaded.')}
          </span>
        )}
      </label>
    </div>
  )
}
