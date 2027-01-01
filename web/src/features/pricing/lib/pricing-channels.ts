import type { PricingChannel } from '../types'

/** A channel can be listed once per group; it still represents one provider. */
export function deduplicatePricingChannels(
  channels: PricingChannel[]
): PricingChannel[] {
  const seen = new Set<string>()
  return channels.filter((channel) => {
    const key = `${channel.type}:${channel.id}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
}
