import { expect, it } from 'vitest'

import type { MediaModelRuntime } from '@/features/playground/types'

import type { StudioItem } from '../../types'
import {
  getEligibleStudioModels,
  getStudioReuseInputs,
} from '../generation-reuse'

it('recreation uses the original inputs instead of optimizer-added references', () => {
  const item: StudioItem = {
    id: 'image',
    mode: 'image',
    prompt: 'brief',
    status: 'ready',
    createdAt: 1,
    urls: ['/result.png'],
    settings: { model: 'image-model' },
    details: { referenceImages: ['/optimizer-image.png'] },
    inputs: {
      prompt: 'brief',
      settings: { model: 'image-model', count: 2 },
      details: { referenceImages: ['/user.png'], seed: 0 },
    },
  }
  const restored = getStudioReuseInputs(item, 'recreate')
  expect(restored).toEqual(item.inputs)
  const edit = getStudioReuseInputs(item, 'edit', item.urls[0])
  expect(edit.details?.referenceImages).toEqual(['/result.png', '/user.png'])
  expect(item.inputs?.details?.referenceImages).toEqual(['/user.png'])
})

it('model eligibility preserves all modalities, conditional caps, settings and prompt limits', () => {
  const inputs = {
    prompt: 'lake',
    settings: { duration: 5, quality: 'hd', ratio: '16:9' },
    details: {
      referenceImages: ['/image.png'],
      referenceAudios: ['/audio.wav'],
      audioEnabled: true,
    },
  }
  const base: MediaModelRuntime = {
    model: 'base',
    reference_image: true,
    audio_reference: true,
    audio: true,
    durations: [5, 10],
    qualities: ['hd'],
    ratios: ['16:9'],
  }
  const models = [
    base,
    { ...base, model: 'no-audio', audio_reference: false },
    { ...base, model: 'shared-limit', max_total_references: 1 },
    {
      ...base,
      model: 'weighted-limit',
      max_total_references: 2,
      reference_audio_weight: 2,
    },
    { ...base, model: 'short', max_prompt_length: 3 },
    { ...base, model: 'wrong-duration', durations: [10] },
    {
      ...base,
      model: 'rule-blocked',
      constraints: [{ durations: [5], max_audio_references: -1 }],
    },
    {
      ...base,
      model: 'presence-blocked',
      constraints: [{ min_audio_references: 1, max_reference_images: -1 }],
    },
    { ...base, model: 'edit-only', edit_mode: 'only' as const },
  ]
  expect(
    getEligibleStudioModels(inputs, 'video', models).map((model) => model.model)
  ).toEqual(['base'])
})
