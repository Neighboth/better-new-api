import { render, screen } from '@testing-library/react'
import i18n from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { expect, it } from 'vitest'

import type { Redemption } from '../../types'
import { RedemptionUsage } from '../redemption-usage'

await i18n
  .use(initReactI18next)
  .init({ lng: 'en', resources: { en: { translation: {} } } })

const code: Redemption = {
  id: 1,
  user_id: 1,
  name: 'shared',
  key: 'shared',
  status: 1,
  quota: 100,
  created_time: 0,
  redeemed_time: 0,
  expired_time: 0,
  used_user_id: 1,
}

it.each([
  { max_uses: 5, used_count: 2, expected: '2 / 5' },
  { max_uses: 0, used_count: 8, expected: '8 / Unlimited' },
  { expected: '1 / 1' },
])(
  'shows current account usage without treating unlimited as zero capacity: $expected',
  (values) => {
    render(
      <I18nextProvider i18n={i18n}>
        <RedemptionUsage redemption={{ ...code, ...values }} />
      </I18nextProvider>
    )
    expect(screen.getByLabelText('Account usage')).toHaveTextContent(
      values.expected
    )
  }
)
