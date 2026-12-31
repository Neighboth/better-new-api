import { describe, expect, test } from 'vitest'

import {
  resolveModelNavigationTarget,
  withSelectedModel,
  withoutSelectedModel,
} from '../model-navigation'

describe('resolveModelNavigationTarget', () => {
  test('uses registered Studio models even without modality metadata and respects the module toggle', () => {
    const model = { model_name: 'legacy-image', try_target: 'studio' } as const
    expect(
      resolveModelNavigationTarget(model, { playground: true, studio: true })
    ).toBe('studio')
    expect(
      resolveModelNavigationTarget(model, { playground: true, studio: false })
    ).toBeNull()
  })

  test('does not override an unavailable or hidden model with modality guesses', () => {
    for (const output of ['text', 'video', 'image']) {
      const model = {
        model_name: 'hidden',
        try_target: '',
        output_modalities: [output],
      } as const
      expect(
        resolveModelNavigationTarget(model, { playground: true, studio: true })
      ).toBeNull()
    }
  })

  test('sends text models to Playground only when Playground is enabled', () => {
    const model = { model_name: 'chat-a', output_modalities: ['text'] }
    expect(
      resolveModelNavigationTarget(model, { playground: true, studio: true })
    ).toBe('playground')
    expect(
      resolveModelNavigationTarget(model, { playground: false, studio: true })
    ).toBeNull()
  })

  test('sends image and video generation models to Studio only when Studio is enabled', () => {
    const image = { model_name: 'image-a', output_modalities: ['image'] }
    const video = { model_name: 'video-a', output_modalities: ['video'] }
    expect(
      resolveModelNavigationTarget(image, { playground: true, studio: true })
    ).toBe('studio')
    expect(
      resolveModelNavigationTarget(video, { playground: true, studio: true })
    ).toBe('studio')
    expect(
      resolveModelNavigationTarget(video, { playground: true, studio: false })
    ).toBeNull()
  })

  test('does not invent a destination for audio-only models without a supported target', () => {
    const audio = { model_name: 'audio-a', output_modalities: ['audio'] }
    expect(
      resolveModelNavigationTarget(audio, { playground: true, studio: true })
    ).toBeNull()
  })

  test('drawer round trip preserves pricing filters and removes only the selected model', () => {
    const filters = {
      search: 'deep',
      group: 'premium',
      tokenUnit: 'M' as const,
      view: 'card' as const,
    }
    const drawerSearch = withSelectedModel(filters, 'chat-a')
    expect(drawerSearch).toEqual({ ...filters, model: 'chat-a' })
    expect(withoutSelectedModel(drawerSearch)).toEqual(filters)
  })
})
