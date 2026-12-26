import { expect, it } from 'vitest'

import type { Redemption } from '../../types'
import {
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
  const form = transformRedemptionToFormDefaults({ ...tokenCode, type: 1, quota: 50 })
  expect(form.type).toBe(1)
  expect(form.quota_dollars).toBe(50)
})
