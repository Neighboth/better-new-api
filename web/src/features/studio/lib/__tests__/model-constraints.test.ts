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

For commercial licensing, please contact support@quantumnous.com
*/

import { describe, expect, it } from 'vitest'

import {
  pickStillValid,
  resolveEffectiveModelOptions,
  DEFAULT_REFERENCE_IMAGE_CAP,
  truncateStudioPrompt,
  getRemainingReferenceCapacity,
} from '../model-constraints'

describe('resolveEffectiveModelOptions', () => {
  it('an audio reference activates the video cap and video references consume weighted shared units', () => {
    const model = {
      reference_image: true,
      max_reference_images: 5,
      audio_reference: true,
      max_audio_references: 3,
      video_reference: true,
      max_video_references: 10,
      max_total_references: 15,
      reference_video_weight: 3,
      constraints: [{ min_audio_references: 1, max_video_references: 4 }],
    }
    expect(resolveEffectiveModelOptions(model).maxVideoReferences).toBe(10)
    const options = resolveEffectiveModelOptions(
      model,
      undefined,
      undefined,
      undefined,
      { images: 5, audio: 1, video: 3 }
    )
    expect(options.maxVideoReferences).toBe(4)
    expect(
      getRemainingReferenceCapacity(4, 3, 15, 15, options.referenceVideoWeight)
    ).toBe(0)
  })
  it('omitted selections still apply the configured default prompt limit', () => {
    expect(
      resolveEffectiveModelOptions({
        default_duration: 5,
        default_quality: 'high',
        default_ratio: '9:16',
        max_prompt_length: 100,
        constraints: [
          {
            durations: [5],
            qualities: ['high'],
            ratios: ['9:16'],
            max_prompt_length: 3,
          },
        ],
      }).maxPromptLength
    ).toBe(3)
  })
  it('returns the configured lists untouched when no rules match', () => {
    const out = resolveEffectiveModelOptions(
      {
        qualities: ['720p', '1080p'],
        durations: [5, 10, 15],
        ratios: ['16:9'],
        reference_image: true,
      },
      5,
      '720p',
      '16:9'
    )
    expect(out.durations).toEqual([5, 10, 15])
    expect(out.qualities).toEqual(['720p', '1080p'])
    expect(out.ratios).toEqual(['16:9'])
    expect(out.referencesAllowed).toBe(true)
    expect(out.maxReferenceImages).toBe(DEFAULT_REFERENCE_IMAGE_CAP)
  })

  it('narrows qualities for a matching duration rule (1080p disappears at 15s)', () => {
    const out = resolveEffectiveModelOptions(
      {
        qualities: ['720p', '1080p'],
        durations: [10, 15],
        reference_image: true,
        constraints: [{ durations: [15], qualities_only: ['720p'] }],
      },
      15,
      '720p'
    )
    expect(out.qualities).toEqual(['720p'])
  })

  it('keeps qualities when the duration does not match the rule', () => {
    const out = resolveEffectiveModelOptions(
      {
        qualities: ['720p', '1080p'],
        durations: [10, 15],
        reference_image: true,
        constraints: [{ durations: [15], qualities_only: ['720p'] }],
      },
      10,
      '1080p'
    )
    expect(out.qualities).toEqual(['720p', '1080p'])
  })

  it('disables reference images at a matching duration (-1 sentinel)', () => {
    const out = resolveEffectiveModelOptions(
      {
        reference_image: true,
        max_reference_images: 5,
        constraints: [{ durations: [10], max_reference_images: -1 }],
      },
      10
    )
    expect(out.referencesAllowed).toBe(false)
    expect(out.maxReferenceImages).toBe(0)
  })

  it('overrides the reference cap at a matching quality', () => {
    const out = resolveEffectiveModelOptions(
      {
        reference_image: true,
        max_reference_images: 5,
        constraints: [{ qualities: ['1080p'], max_reference_images: 2 }],
      },
      undefined,
      '1080p'
    )
    expect(out.maxReferenceImages).toBe(2)
  })

  it('applies later rules over earlier ones per field', () => {
    const out = resolveEffectiveModelOptions(
      {
        reference_image: true,
        max_reference_images: 5,
        constraints: [
          { qualities: ['1080p'], max_reference_images: 2 },
          { qualities: ['1080p'], max_reference_images: 1 },
        ],
      },
      undefined,
      '1080p'
    )
    expect(out.maxReferenceImages).toBe(1)
  })

  it('disables references entirely when the master switch is off', () => {
    const out = resolveEffectiveModelOptions(
      { reference_image: false, max_reference_images: 12 },
      undefined,
      undefined
    )
    expect(out.referencesAllowed).toBe(false)
    expect(out.maxReferenceImages).toBe(0)
  })

  it('narrows durations for a matching ratio rule', () => {
    const out = resolveEffectiveModelOptions(
      {
        durations: [5, 10, 15],
        ratios: ['16:9', '9:16'],
        reference_image: true,
        constraints: [{ ratios: ['9:16'], durations_only: [5] }],
      },
      undefined,
      undefined,
      '9:16'
    )
    expect(out.durations).toEqual([5])
  })
})

describe('pickStillValid', () => {
  it('keeps the selection when it is still offered', () => {
    expect(pickStillValid(10, [5, 10, 15])).toBe(10)
  })
  it('falls back to the first option when the selection disappeared', () => {
    expect(pickStillValid(15, [10])).toBe(10)
  })
  it('returns undefined for an empty list', () => {
    expect(pickStillValid(15, [])).toBeUndefined()
  })
})

describe('Studio prompt limits', () => {
  it('truncates by UTF-16 character units without splitting a surrogate pair', () => {
    expect(truncateStudioPrompt('A😀B', 3)).toBe('A😀')
    expect(truncateStudioPrompt('A😀B', 2)).toBe('A')
  })
})

describe('Studio modality reference quotas', () => {
  it('keeps independent modality caps and applies a shared cap and conditional override', () => {
    const options = resolveEffectiveModelOptions(
      {
        reference_image: true,
        max_reference_images: 5,
        max_total_references: 15,
        max_prompt_length: 12000,
        audio_reference: true,
        max_audio_references: 3,
        video_reference: true,
        max_video_references: 10,
        constraints: [
          {
            durations: [10],
            max_total_references: 12,
            max_prompt_length: 8000,
            max_audio_references: -1,
          },
        ],
      },
      10
    )

    expect(options.maxReferenceImages).toBe(5)
    expect(options.maxAudioReferences).toBe(0)
    expect(options.maxVideoReferences).toBe(10)
    expect(options.maxTotalReferences).toBe(12)
    expect(options.maxPromptLength).toBe(8000)
  })

  it('reserves shared quota after another modality uses its independent cap', () => {
    const imageCap = 5
    const videoCap = 10
    const audioCap = 3
    const sharedCap = 15
    const imagesSelected = 5
    const videosSelected = 9
    const totalSelected = imagesSelected + videosSelected

    expect(
      getRemainingReferenceCapacity(audioCap, 0, sharedCap, totalSelected)
    ).toBe(1)
    expect(
      getRemainingReferenceCapacity(videoCap, videosSelected, sharedCap, 15)
    ).toBe(0)
    expect(getRemainingReferenceCapacity(imageCap, 0, 0, 0)).toBe(5)
  })
})
