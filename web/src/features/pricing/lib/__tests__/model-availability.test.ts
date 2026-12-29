/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com>
*/
import { describe, expect, it } from 'vitest'

import {
  modelAvailabilityFromChannels,
  type ChannelUptimeSource,
} from '../uptime'

const HOUR = 3600
const NOW = Date.UTC(2026, 9, 30, 12, 30, 0) / 1000
const SLOT_COUNT = 24

function historyOf(
  providerIndex: number,
  providerCount: number,
  failingSlot: number | null = null
): (number | null)[] {
  return Array.from({ length: SLOT_COUNT }, (_, slot) => {
    if (slot === failingSlot) return 0
    // Every provider fails intermittently, never all in the same hour: a
    // provider with the matching index misses every providerCount-th hour.
    return (slot + providerIndex) % providerCount === 0 ? 0 : 100
  })
}

describe('modelAvailabilityFromChannels', () => {
  it('reports 100% green when at least one provider answers every hour', () => {
    const channels: ChannelUptimeSource[] = Array.from(
      { length: 14 },
      (_, index) => ({
        uptime: 92,
        uptime_history: historyOf(index, 14),
      })
    )

    const availability = modelAvailabilityFromChannels(channels, NOW * 1000)

    expect(availability.rate).toBe(100)
    expect(availability.bars).toHaveLength(SLOT_COUNT)
    expect(availability.bars.every((bar) => bar.level === 'ok')).toBe(true)
  })

  it('marks an hour red only when every measured provider failed in it', () => {
    const firstHistory = historyOf(0, 4)
    const secondHistory = historyOf(1, 4)
    // Both providers fail in the oldest hour of the window.
    firstHistory[0] = 0
    secondHistory[0] = 0
    const channels: ChannelUptimeSource[] = [
      { uptime: 95, uptime_history: firstHistory },
      { uptime: 90, uptime_history: secondHistory },
    ]

    const availability = modelAvailabilityFromChannels(channels, NOW * 1000)

    expect(availability.bars[0].level).toBe('bad')
    expect(availability.bars[23].level).toBe('ok')
    expect(availability.rate).toBeLessThan(100)
  })

  it('keeps an hour without requests green and unmeasured', () => {
    const channels: ChannelUptimeSource[] = [
      { uptime_history: [null, null, 100] },
      { uptime_history: [null, null, 90] },
    ]

    const availability = modelAvailabilityFromChannels(channels, NOW * 1000)

    expect(availability.bars[21].level).toBe('ok')
    expect(availability.bars[21].requests).toBe(0)
    expect(availability.bars[23].level).toBe('ok')
    expect(availability.rate).toBe(100)
  })

  it('falls back to the best provider rate when no hourly history exists', () => {
    const availability = modelAvailabilityFromChannels(
      [{ uptime: 98.5 }, { uptime: 91.2 }],
      NOW * 1000
    )

    expect(availability.rate).toBe(98.5)
    expect(availability.bars.every((bar) => bar.level === 'ok')).toBe(true)
  })

  it('has no rate when no channel published a measurement', () => {
    const availability = modelAvailabilityFromChannels([], NOW * 1000)

    expect(availability.rate).toBeNull()
    expect(availability.bars.every((bar) => bar.level === 'ok')).toBe(true)
  })

  it('aligns a shorter channel history to the newest hours of the window', () => {
    const availability = modelAvailabilityFromChannels(
      [{ uptime_history: [0] }],
      NOW * 1000
    )

    expect(availability.bars[22].level).toBe('ok')
    expect(availability.bars[23].level).toBe('bad')
    expect(availability.bars[23].ts).toBe(
      NOW - (NOW % HOUR)
    )
  })
})
