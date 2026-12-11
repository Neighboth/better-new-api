import { useQuery } from '@tanstack/react-query'
import { useDeferredValue, useState, type AriaAttributes } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { searchUsers } from '@/features/users/api'

export function SettingsUserSelect(
  props: {
    id?: string
    selected: number[]
    onChange: (users: number[]) => void
    className?: string
  } & Pick<AriaAttributes, 'aria-label' | 'aria-describedby' | 'aria-invalid'>
) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const keyword = useDeferredValue(search)
  const users = useQuery({
    queryKey: ['settings-exempt-users', keyword],
    queryFn: async () => {
      const result = await searchUsers({ keyword, page_size: 50 })
      if (!result.success) {
        throw new Error(result.message || t('Failed to load users'))
      }
      return result.data?.items ?? []
    },
    staleTime: 60_000,
  })

  return (
    <MultiSelect
      id={props.id}
      aria-label={props['aria-label'] ?? t('Search and select users...')}
      aria-describedby={props['aria-describedby']}
      aria-invalid={props['aria-invalid']}
      options={(users.data ?? []).map((user) => ({
        value: String(user.id),
        label: `${user.username} (#${user.id})`,
      }))}
      selected={props.selected.map(String)}
      onChange={(values) => props.onChange(values.map(Number))}
      onSearchChange={setSearch}
      placeholder={t('Search and select users...')}
      className={props.className}
      emptyText={
        users.isError ? t('Failed to load users') : t('No matching items')
      }
    />
  )
}
