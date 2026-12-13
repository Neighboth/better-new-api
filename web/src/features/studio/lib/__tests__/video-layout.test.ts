import { describe, expect, it } from 'vitest'

import { fitVideoFrame, getVideoFrameAspectRatio } from '../video-layout-utils'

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

  it.each([
    { media: [720, 1280], area: [640, 360], expected: [202.5, 360] },
    { media: [1920, 1080], area: [180, 300], expected: [180, 101.25] },
    { media: [100, 10000], area: [180, 120], expected: [1.2, 120] },
    { media: [10000, 100], area: [180, 120], expected: [180, 1.8] },
    { media: [0, 0], area: [160, 160], expected: [160, 90] },
    { media: [720, 1280], area: [0, 0], expected: [0, 0] },
  ])(
    'fits $media inside $area without cropping or distortion',
    ({ media, area, expected }) => {
      const fitted = fitVideoFrame(area[0], area[1], media[0], media[1])
      expect(fitted.width).toBeCloseTo(expected[0])
      expect(fitted.height).toBeCloseTo(expected[1])
    }
  )
})
