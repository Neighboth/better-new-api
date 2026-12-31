import i18n from 'i18next'
import { expect, it } from 'vitest'

import type { Redemption } from '../../types'
import {
  getRedemptionFormSchema,
  REDEMPTION_FORM_DEFAULT_VALUES,
  transformFormDataToPayload,
  transformRedemptionToFormDefaults,
} from '../redemption-form'

const tokenCode: Redemption = {
  id: 5,
  user_id: 1,
  name: 'tokens-pack',
  key: 'k'.repeat(32),
  status: 1,
  quota: 5_000_000,
  type: 2,
  created_time: 1000,
  redeemed_time: 0,
  expired_time: 0,
  used_user_id: 0,
}

it('keeps the token unit type and raw amount in the create payload', () => {
  const payload = transformFormDataToPayload({
    name: 'tokens-pack',
    type: 2,
    model_filter_mode: 'none',
    models: [],
    quota_dollars: 5_000_000,
    count: 1,
  })
  expect(payload.type).toBe(2)
  expect(payload.quota).toBe(5_000_000)
})

it('keeps the request unit type and raw amount when editing', () => {
  const form = transformRedemptionToFormDefaults({
    ...tokenCode,
    type: 1,
    quota: 50,
  })
  expect(form.type).toBe(1)
  expect(form.quota_dollars).toBe(50)
})

it('defaults to one distinct account and preserves explicit unlimited zero', () => {
  expect(
    transformFormDataToPayload(REDEMPTION_FORM_DEFAULT_VALUES)
  ).toMatchObject({ max_uses: 1 })
  const form = transformRedemptionToFormDefaults({ ...tokenCode, max_uses: 0 })
  expect(transformFormDataToPayload(form)).toMatchObject({ max_uses: 0 })
})

it.each([-1, 1.5, 2147483648])(
  'rejects invalid distinct-account limit %s',
  (max_uses) => {
    const result = getRedemptionFormSchema(i18n.t).safeParse({
      ...REDEMPTION_FORM_DEFAULT_VALUES,
      name: 'valid',
      max_uses,
    })
    expect(result.success).toBe(false)
    if (!result.success) {
      expect(
        result.error.issues.find((issue) => issue.path[0] === 'max_uses')
          ?.message
      ).toBe(
        'Distinct-account limit must be an integer between 0 and 2147483647'
      )
    }
  }
)
