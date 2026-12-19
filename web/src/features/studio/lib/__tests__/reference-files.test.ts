import { expect, it } from 'vitest'

import {
  referenceFileAccept,
  referenceFileAllowed,
  referenceFileLimitMiB,
} from '../reference-files'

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

it('format allowlists are case-insensitive and empty means every format', () => {
  expect(referenceFileAllowed(undefined, 'REF.PNG')).toBe(true)
  expect(referenceFileAllowed({ allowed_formats: [] }, 'ref.jpg')).toBe(true)
  expect(
    referenceFileAllowed({ allowed_formats: ['PNG', '.jpg'] }, 'REF.PNG')
  ).toBe(true)
  expect(
    referenceFileAllowed({ allowed_formats: ['png'] }, 'reference.jpeg')
  ).toBe(false)
  expect(
    referenceFileAccept({ allowed_formats: ['png', 'mp4'] }, 'image')
  ).toBe('.png')
  expect(referenceFileAccept({ allowed_formats: ['png'] }, 'video')).toBe(
    'video/*'
  )
})
