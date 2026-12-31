import { useTranslation } from 'react-i18next'

import type { Redemption } from '../types'

export function RedemptionUsage(props: { redemption: Redemption }) {
  const { t } = useTranslation()
  const code = props.redemption
  const used =
    code.used_count ?? (code.used_user_id > 0 || code.status === 3 ? 1 : 0)
  const limit = code.max_uses ?? 1
  return (
    <span className='text-sm tabular-nums' aria-label={t('Account usage')}>
      {used} / {limit === 0 ? t('Unlimited') : limit}
    </span>
  )
}
