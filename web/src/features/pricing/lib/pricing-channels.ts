import type { PricingChannel } from '../types'

function normalizedProviderName(name: string): string {
  return name.trim().replaceAll(/\s+/g, ' ').toLocaleLowerCase()
}

function sameOptionalNumber(left?: number, right?: number): boolean {
  return left === right
}

function sameHistory(
  left?: (number | null)[],
  right?: (number | null)[]
): boolean {
  if (left === right) return true
  if (!left || !right || left.length !== right.length) return false
  return left.every((value, index) => value === right[index])
}

function samePricingChannel(left: PricingChannel, right: PricingChannel) {
  return (
    left.group === right.group &&
    left.input_price === right.input_price &&
    left.output_price === right.output_price &&
    left.cache_price === right.cache_price &&
    left.response_time === right.response_time &&
    sameOptionalNumber(left.tps, right.tps) &&
    sameOptionalNumber(left.ttft, right.ttft) &&
    sameOptionalNumber(left.uptime, right.uptime) &&
    sameHistory(left.uptime_history, right.uptime_history)
  )
}

/**
 * Removes only exact duplicate provider rows. Channels with the same provider
 * name/type but different groups, prices or measurements remain visible.
 */
export function deduplicatePricingChannels(
  channels: PricingChannel[]
): PricingChannel[] {
  const seen = new Map<string, PricingChannel[]>()
  const result: PricingChannel[] = []

  for (const channel of channels) {
    const key = `${channel.type}:${normalizedProviderName(channel.name)}`
    const candidates = seen.get(key) ?? []
    if (
      candidates.some((candidate) => samePricingChannel(candidate, channel))
    ) {
      continue
    }
    candidates.push(channel)
    seen.set(key, candidates)
    result.push(channel)
  }

  return result
}
