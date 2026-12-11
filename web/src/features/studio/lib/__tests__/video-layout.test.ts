import { describe, expect, it } from 'vitest'

import { getVideoFrameAspectRatio } from '../video-layout-utils'

describe('Studio video frame sizing', () => {
  it('uses the media dimensions for landscape and portrait videos', () => {
    expect(getVideoFrameAspectRatio(1920, 1080)).toBe('1920 / 1080')
    expect(getVideoFrameAspectRatio(720, 1280)).toBe('720 / 1280')
  })

  it('uses a landscape fallback until valid media dimensions are available', () => {
    expect(getVideoFrameAspectRatio()).toBe('16 / 9')
    expect(getVideoFrameAspectRatio(720, 0)).toBe('16 / 9')
    expect(getVideoFrameAspectRatio(Number.NaN, 1280)).toBe('16 / 9')
  })
})
