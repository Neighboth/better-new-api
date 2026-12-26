import { describe, expect, it } from 'vitest'

import { formatRedemptionQuota } from '../format'

describe('formatRedemptionQuota', () => {
  it('shows the request unit for request redemption codes', () => {
    expect(formatRedemptionQuota(1500, 1, (key) => key)).toBe(
      `${(1500).toLocaleString()} Requests`
    )
  })

  it('shows the token unit for token redemption codes', () => {
    expect(formatRedemptionQuota(7_000_000, 2, (key) => key)).toBe('7M Token')
    expect(formatRedemptionQuota(1500, 2, (key) => key)).toBe(
      `${(1500).toLocaleString()} Token`
    )
  })

  it('keeps the currency format for balance redemption codes', () => {
    const balance = formatRedemptionQuota(500000, 0)
    expect(balance).not.toContain('Token')
    expect(balance).not.toContain('Requests')
    expect(balance).toMatch(/1/)
  })
})
