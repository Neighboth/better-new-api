import { describe, expect, it } from 'vitest'

import { LOG_TYPE_ENUM, LOG_TYPES } from '../../constants'
import { getLogTypeConfig, isDisplayableLogType } from '../utils'

describe('mail usage logs', () => {
  it('keeps mail delivery logs visible in the common log table', () => {
    expect(LOG_TYPE_ENUM.MAIL).toBe(8)
    expect(isDisplayableLogType(LOG_TYPE_ENUM.MAIL)).toBe(true)
    expect(getLogTypeConfig(LOG_TYPE_ENUM.MAIL).label).toBe('Mail')
    expect(LOG_TYPES.some((type) => type.value === LOG_TYPE_ENUM.MAIL)).toBe(
      true
    )
  })
})
