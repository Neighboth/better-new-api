import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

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
        <select
          className='border-input bg-background flex h-9 w-full rounded-md border px-3 text-sm font-normal'
          value={props.provider}
          onChange={(event) => props.onProviderChange(event.target.value)}
        >
          <option value=''>{t('No official status')}</option>
          {providersQuery.data?.map((provider) => (
            <option key={provider.id} value={provider.id}>
              {provider.name}
            </option>
          ))}
        </select>
        <span className='text-muted-foreground block font-normal'>
          {t(
            'Only built-in status providers are allowed; arbitrary status URLs are not fetched.'
          )}
        </span>
      </label>

      <label className='space-y-1.5 text-xs font-medium'>
        <span>{t('Published component')}</span>
        <select
          className='border-input bg-background flex h-9 w-full rounded-md border px-3 text-sm font-normal disabled:opacity-60'
          value={props.component}
          disabled={!props.provider || componentsQuery.isLoading}
          onChange={(event) => props.onComponentChange(event.target.value)}
        >
          <option value=''>
            {componentsQuery.isLoading
              ? t('Loading components...')
              : t('Select a component')}
          </option>
          {componentsQuery.data?.map((component) => (
            <option key={component.id} value={component.id}>
              {component.name}
            </option>
          ))}
        </select>
        {componentsQuery.isError && (
          <span className='text-destructive block font-normal'>
            {t('Published components could not be loaded.')}
          </span>
        )}
      </label>
    </div>
  )
}
