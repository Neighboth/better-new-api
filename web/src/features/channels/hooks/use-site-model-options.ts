import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { getSiteModels } from '../api'

function siteModelOptions(response: Awaited<ReturnType<typeof getSiteModels>>) {
  return (response.data ?? []).map((model) => {
    const name =
      typeof model.display_name === 'string' ? model.display_name.trim() : ''
    return { value: model.id, label: name || model.id }
  })
}

/** Only the channel editor needs the provider catalogue. Policies use configured IDs. */
export function useSiteModelOptions(enabled = true) {
  const { t } = useTranslation()
  const models = useQuery({
    queryKey: ['site-models'],
    queryFn: getSiteModels,
    enabled,
    select: siteModelOptions,
    staleTime: 60_000,
  })
  let modelEmptyText = t('No matching items')
  if (models.isPending) modelEmptyText = t('Loading...')
  if (models.isError) modelEmptyText = t('Failed to load models')
  return { modelOptions: models.data ?? [], modelEmptyText }
}
