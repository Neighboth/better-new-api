import { describe, expect, it } from 'vitest'

import { partitionStudioMediaFiles } from '../studio-media'

describe('Studio mixed reference uploads', () => {
  it('keeps a video source when an image is added later', () => {
    const image = new File(['image'], 'reference.png', { type: 'image/png' })
    const picked = partitionStudioMediaFiles([image], true)
    expect(picked.source).toBeUndefined()
    expect(picked.images).toEqual([image])
  })

  it('keeps a single image as the edit source', () => {
    const image = new File(['image'], 'source.png', { type: 'image/png' })
    const picked = partitionStudioMediaFiles([image], false)
    expect(picked.source).toBe(image)
    expect(picked.sourceType).toBe('image')
    expect(picked.images).toEqual([])
  })

  it('accepts images and a source video in the same selection', () => {
    const image = new File(['image'], 'reference.png', { type: 'image/png' })
    const video = new File(['video'], 'source.mp4', { type: 'video/mp4' })
    const picked = partitionStudioMediaFiles([image, video], false)
    expect(picked.source).toBe(video)
    expect(picked.images).toEqual([image])
    expect(picked.videos).toEqual([])
  })

  it('routes additional videos and audio to their own reference lists', () => {
    const video = new File(['video'], 'reference.mp4', { type: 'video/mp4' })
    const audio = new File(['audio'], 'reference.mp3', { type: 'audio/mpeg' })
    const picked = partitionStudioMediaFiles([video, audio], true)
    expect(picked.source).toBeUndefined()
    expect(picked.videos).toEqual([video])
    expect(picked.audios).toEqual([audio])
  })
})
