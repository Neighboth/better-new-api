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

it('removes exact duplicate provider rows while preserving the first row', () => {
  const first = channel({ id: 1 })
  const duplicate = channel({ id: 2, name: 'openai' })

  expect(deduplicatePricingChannels([first, duplicate])).toEqual([first])
})

it('keeps same-name providers when their prices or groups differ', () => {
  const cheaper = channel({ id: 1, input_price: 0.5 })
  const defaultPrice = channel({ id: 2 })
  const alternateGroup = channel({ id: 3, group: 'vip' })

  expect(
    deduplicatePricingChannels([cheaper, defaultPrice, alternateGroup])
  ).toEqual([cheaper, defaultPrice, alternateGroup])
})

it('keeps providers with different channel types even when names match', () => {
  const chat = channel({ id: 1, type: 1 })
  const responses = channel({ id: 2, type: 2 })

  expect(deduplicatePricingChannels([chat, responses])).toEqual([
    chat,
    responses,
  ])
})
