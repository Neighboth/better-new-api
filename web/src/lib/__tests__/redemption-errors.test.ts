import { expect, test } from 'vitest'

import { getServerErrorMessageKey } from '../server-error-message'

test.each([
  ['REDEEM_LIMIT_REACHED', 'Redemption code usage limit reached'],
  ['REDEEM_ALREADY_USED', 'You have already used this redemption code'],
  [
    'REDEMPTION_INVALID_LIMIT',
    'Distinct-account limit must be an integer between 0 and 2147483647',
  ],
])(
  'maps %s to a translatable message instead of raw server detail',
  (code, message) => {
    expect(
      getServerErrorMessageKey({
        response: { data: { code, message: 'raw database detail' } },
      })
    ).toBe(message)
  }
)
