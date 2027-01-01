import { expect, it } from 'vitest'

import type { PricingChannel } from '../../types'
import { deduplicatePricingChannels } from '../pricing-channels'

function channel(overrides: Partial<PricingChannel> = {}): PricingChannel {
  return {
    id: 1,
    name: ' OpenAI ',
    type: 1,
    group: 'default',
    input_price: 1,
    output_price: 2,
    response_time: 500,
    ...overrides,
  }
}

it('shows one provider for the same channel across five group and price rows', () => {
  const first = channel({ id: 1 })
  const rows = ['vip', 'premium', 'pro', 'staff'].map((group, index) =>
    channel({ id: 1, group, input_price: index + 2 })
  )
  expect(deduplicatePricingChannels([first, ...rows])).toEqual([first])
})

it('keeps different channels even when every visible provider field matches', () => {
  const cheaper = channel({ id: 1 })
  const defaultPrice = channel({ id: 2 })
  expect(deduplicatePricingChannels([cheaper, defaultPrice])).toEqual([
    cheaper,
    defaultPrice,
  ])
})

it('keeps providers with different channel types even when names match', () => {
  const chat = channel({ id: 1, type: 1 })
  const responses = channel({ id: 2, type: 2 })

  expect(deduplicatePricingChannels([chat, responses])).toEqual([
    chat,
    responses,
  ])
})
