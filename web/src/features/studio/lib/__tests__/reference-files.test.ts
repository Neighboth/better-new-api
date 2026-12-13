import { expect, it } from 'vitest'

import { referenceFileLimitMiB } from '../reference-files'

it('file limits resolve format overrides before kind defaults without an unlimited setting', () => {
  const limits = {
    image_max_mib: 2,
    audio_max_mib: 3,
    video_max_mib: 24,
    format_max_mib: { png: 4 },
  }
  expect(referenceFileLimitMiB(limits, 'REF.PNG', 'image')).toBe(4)
  expect(referenceFileLimitMiB(limits, 'ref.jpg', 'image')).toBe(2)
  expect(referenceFileLimitMiB(limits, 'ref.wav', 'audio')).toBe(3)
  expect(referenceFileLimitMiB(limits, 'ref.mp4', 'video')).toBe(24)
  expect(referenceFileLimitMiB(undefined, 'ref.mp4', 'video')).toBe(8)
  expect(
    referenceFileLimitMiB({ video_max_mib: 257 }, 'ref.mp4', 'video')
  ).toBe(0)
})
