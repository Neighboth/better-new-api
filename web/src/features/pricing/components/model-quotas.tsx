import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

type WindowLimits = {
  seconds: number
  requests: number
  input: number
  output: number
  total: number
}

export function ModelQuotas(props: { name: string; selectedGroup?: string }) {
  const { t } = useTranslation()
  const id = useAuthStore((s) => s.auth.user?.id)
  const group = useAuthStore((s) => s.auth.user?.group)
  const effectiveGroup =
    props.selectedGroup && props.selectedGroup !== 'all'
      ? props.selectedGroup
      : group
  const limits = useQuery({
    queryKey: ['model-quotas', id, effectiveGroup, props.name],
    enabled: Boolean(id && props.name),
    retry: false,
    queryFn: async () => {
      const response = await api.get<{ data: WindowLimits[] }>(
        '/api/user/rate_limit',
        { params: { model: props.name, group: effectiveGroup } }
      )
      return response.data.data
    },
  })
  if (!id) return null
  if (limits.isError) {
    return (
      <p role='alert'>
        {t('Model quotas')}: {t('Failed to load models')}
      </p>
    )
  }
  if (!limits.data?.length) return null
  return (
    <section className='space-y-2'>
      <h3 className='text-sm font-medium'>{t('Model quotas')}</h3>
      {limits.data.map((rule) => (
        <div
          key={JSON.stringify(rule)}
          className='flex flex-wrap gap-3 rounded-lg border p-3 text-sm'
        >
          <strong>
            {rule.seconds} {t('seconds')}
          </strong>
          {rule.requests > 0 && (
            <span>
              {t('Requests')}: {rule.requests}
            </span>
          )}
          {rule.input > 0 && (
            <span>
              {t('Input tokens')}: {rule.input}
            </span>
          )}
          {rule.output > 0 && (
            <span>
              {t('Output tokens')}: {rule.output}
            </span>
          )}
          {rule.total > 0 && (
            <span>
              {t('Total tokens')}: {rule.total}
            </span>
          )}
        </div>
      ))}
    </section>
  )
}
