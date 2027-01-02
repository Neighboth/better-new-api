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
  barsFromHistory,
  bucketLevel,
  modelAvailabilityFromChannels,
} from '../uptime'

describe('truthful availability', () => {
  it('displays unmeasured hours as healthy without inventing requests', () => {
    expect(bucketLevel(undefined)).toBe('ok')
    expect(barsFromHistory([null])[23]).toMatchObject({
      level: 'ok',
      rate: 100,
      requests: 0,
    })
  })

  it('does not infer model success from channel-wide rates without model request counts', () => {
    const result = modelAvailabilityFromChannels([
      { uptime: 99, uptime_history: [10, 100] },
      { uptime: 98, uptime_history: [100, 20] },
    ])
    expect(result.rate).toBe(100)
    expect(
      result.bars.every((bar) => bar.level === 'ok' && bar.requests === 0)
    ).toBe(true)
  })
})
